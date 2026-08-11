/*
 *
 * * OCI Native Ingress Controller
 * *
 * * Copyright (c) 2023 Oracle America, Inc. and its affiliates.
 * * Licensed under the Universal Permissive License v 1.0 as shown at https://oss.oracle.com/licenses/upl/
 *
 */

package state

import (
	"fmt"
	"reflect"
	"strings"

	ociloadbalancer "github.com/oracle/oci-go-sdk/v65/loadbalancer"
	"github.com/oracle/oci-native-ingress-controller/api/v1beta1"
	"github.com/oracle/oci-native-ingress-controller/pkg/metric"
	"github.com/oracle/oci-native-ingress-controller/pkg/util"
	"github.com/pkg/errors"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/sets"
	corelisters "k8s.io/client-go/listers/core/v1"
	networkinglisters "k8s.io/client-go/listers/networking/v1"
	"k8s.io/klog/v2"
)

const (
	ArtifactTypeSecret      = "secret"
	ArtifactTypeCertificate = "certificate"

	PortConflictMessage              = "validation failure: service port %d configured with multiple certificates or secrets"
	Http2RequiresTlsMessage          = "validation failure: listener port %d uses HTTP2 while TLS is explicitly disabled"
	MtlsConflictMessage              = "validation failure: listener port %d configured with multiple mTLS configurations"
	MtlsRequiresTlsMessage           = "validation failure: listener port %d enables mTLS without TLS"
	HealthCheckerConflictMessage     = "validation failure: conflict with health checker configured for backend set %s"
	PolicyConflictMessage            = "validation failure: conflict with policy configured for backend set %s"
	ProtocolConflictMessage          = "validation failure: conflict with protocol configured for listener %d"
	DefaultBackendSetConflictMessage = "validation failure: conflict with default backend set for TCP listener %d"
	SessionPersistenceEmptyMessage   = "validation failure: empty session persistence configuration for backend set %s"
)

type TlsConfig struct {
	Artifact string
	Type     string
}

// MtlsConfig is listener-only: backend TLS trust is independent from client
// certificate validation at the public listener.
type MtlsConfig struct {
	TrustedCertificateAuthorityIds []string
	VerifyDepth                    int
}

type StateStore struct {
	IngressClassLister     networkinglisters.IngressClassLister
	IngressLister          networkinglisters.IngressLister
	ServiceLister          corelisters.ServiceLister
	IngressGroupState      IngressClassState
	IngressState           map[string]IngressState
	ingressClassParameters *v1beta1.IngressClassParameters
	metricsCollector       *metric.IngressCollector
}

type IngressClassState struct {
	BackendSets                     sets.String
	BackendSetHealthCheckerMap      map[string]*ociloadbalancer.HealthCheckerDetails
	BackendSetPolicyMap             map[string]string
	BackendSetTLSConfigMap          map[string]TlsConfig
	BackendSetSessionPersistenceMap map[string]SessionPersistence
	Listeners                       sets.Int32
	ListenerProtocolMap             map[int32]string
	ListenerTLSConfigMap            map[int32]TlsConfig
	ListenerMtlsConfigMap           map[int32]MtlsConfig
	ListenerDefaultBsMap            map[int32]string
}

type IngressState struct {
	BackendSets sets.String
	Ports       sets.Int32
	ClassName   string
}

// SessionPersistence holds desired session persistence config for a backend set.
// Exactly one of the pointers should be non-nil. If both are nil and the session
// persistence annotation is present on the ingress, this is treated as a validation error.
// If no annotation is present, both may be nil (persistence disabled).
type SessionPersistence struct {
	AppCookie *ociloadbalancer.SessionPersistenceConfigurationDetails
	LbCookie  *ociloadbalancer.LbCookieSessionPersistenceConfigurationDetails
}

func NewStateStore(ingressClassLister networkinglisters.IngressClassLister,
	ingressLister networkinglisters.IngressLister,
	serviceLister corelisters.ServiceLister, collector *metric.IngressCollector) *StateStore {
	return NewStateStoreWithIngressClassParameters(ingressClassLister, ingressLister, serviceLister, nil, collector)
}

// NewStateStoreWithIngressClassParameters constructs a state store that can
// apply class-wide and per-port listener defaults. NewStateStore retains its
// original signature for source compatibility.
func NewStateStoreWithIngressClassParameters(ingressClassLister networkinglisters.IngressClassLister,
	ingressLister networkinglisters.IngressLister, serviceLister corelisters.ServiceLister,
	parameters *v1beta1.IngressClassParameters, collector *metric.IngressCollector) *StateStore {
	return &StateStore{
		IngressClassLister:     ingressClassLister,
		IngressLister:          ingressLister,
		ServiceLister:          serviceLister,
		IngressGroupState:      IngressClassState{},
		IngressState:           map[string]IngressState{},
		ingressClassParameters: parameters,
		metricsCollector:       collector,
	}
}

func (s *StateStore) BuildState(ingressClass *networkingv1.IngressClass) error {

	startBuildTime := util.GetCurrentTimeInUnixMillis()
	klog.Infof("Starting to build state for ingress class %s", ingressClass.Name)
	if err := util.ValidateListenerDefaults(s.ingressClassParameters); err != nil {
		return fmt.Errorf("validation failure: %w", err)
	}
	ingressList, err := s.IngressLister.List(labels.Everything())
	if err != nil {
		return errors.Wrap(err, "error listing ingress")
	}

	var ingressGroup []*networkingv1.Ingress
	for _, ing := range ingressList {
		if ((ing.Spec.IngressClassName == nil && ingressClass.Annotations[util.IngressClassIsDefault] == "true") ||
			(ing.Spec.IngressClassName != nil && ingressClass.Name == *ing.Spec.IngressClassName)) &&
			!util.IsIngressDeleting(ing) {
			ingressGroup = append(ingressGroup, ing)
		}
	}

	klog.Infof("Found %d ingress resources related to ingress class %s", len(ingressGroup), ingressClass.Name)
	bsTLSConfigMap := make(map[string]TlsConfig)
	listenerProtocolMap := make(map[int32]string)
	listenerTLSConfigMap := make(map[int32]TlsConfig)
	listenerMtlsConfigMap := make(map[int32]MtlsConfig)
	listenerDefaultBsMap := make(map[int32]string)
	bsHealthCheckerMap := make(map[string]*ociloadbalancer.HealthCheckerDetails)
	bsPolicyMap := make(map[string]string)
	bsSessionPersistenceMap := make(map[string]SessionPersistence)
	allBackendSets := sets.NewString(util.DefaultBackendSetName)
	allListeners := sets.NewInt32()

	bsHealthCheckerMap[util.DefaultBackendSetName] = util.GetDefaultHeathChecker()
	bsPolicyMap[util.DefaultBackendSetName] = util.DefaultBackendSetRoutingPolicy

	for _, ing := range ingressGroup {
		hostSecretMap := make(map[string]string)
		tlsConfiguredHosts := sets.NewString()
		desiredPorts := sets.NewInt32()
		// we always expect the default_ingress backendset
		desiredBackendSets := sets.NewString(util.DefaultBackendSetName)

		// For now, we ignore TLS spec for TCP ingresses, revisit this if required in future
		if !util.IsIngressProtocolTCP(ing) {
			for ingressItem := range ing.Spec.TLS {
				ingressTls := ing.Spec.TLS[ingressItem]
				for j := range ingressTls.Hosts {
					host := ingressTls.Hosts[j]
					tlsConfiguredHosts.Insert(host)
					hostSecretMap[host] = ingressTls.SecretName
				}
			}
		}

		for _, rule := range ing.Spec.Rules {
			host := rule.Host
			if !util.HasHTTPPaths(rule) {
				klog.V(4).InfoS("skipping ingress rule without HTTP paths while building state", "ingress", klog.KObj(ing), "host", host)
				continue
			}

			for _, path := range rule.HTTP.Paths {
				if !util.HasServiceBackend(path) {
					util.LogAndPublishIngressBackendValidationWarning(nil, ing, host, path, " while building state")
					continue
				}
				serviceName, servicePort, err := util.PathToServiceAndPort(ing.Namespace, path, s.ServiceLister)
				if err != nil {
					return errors.Wrap(err, "error finding service and port")
				}

				listenerPort, err := util.DetermineListenerPort(ing, &tlsConfiguredHosts, host, servicePort)
				if err != nil {
					return errors.Wrap(err, "error determining listener port")
				}

				desiredPorts.Insert(listenerPort)
				allListeners.Insert(listenerPort)
				listenerDefaults := util.ResolveListenerDefaults(s.ingressClassParameters, listenerPort)
				listenerProtocol := util.DetermineListenerProtocol(ing, listenerDefaults)

				bsName := util.GenerateBackendSetName(ing.Namespace, serviceName, servicePort)
				desiredBackendSets.Insert(bsName)
				allBackendSets.Insert(bsName)

				err = validateListenerProtocolWithDefaults(ing, listenerDefaults, listenerProtocolMap, listenerPort)
				if err != nil {
					return err
				}

				err = validateListenerDefaultBackendSetForProtocol(listenerProtocol, listenerDefaultBsMap, listenerPort, bsName)
				if err != nil {
					return err
				}

				err = validateBackendSetHealthChecker(ing, bsHealthCheckerMap, bsName)
				if err != nil {
					return err
				}

				err = validateBackendSetPolicy(ing, bsPolicyMap, bsName)
				if err != nil {
					return err
				}

				err = validateBackendSetSessionPersistence(ing, bsSessionPersistenceMap, bsName)
				if err != nil {
					return err
				}

				err = validateTlsConfigWithDefaults(ing, listenerDefaults, listenerProtocol, listenerPort, bsName, host,
					listenerTLSConfigMap, bsTLSConfigMap, hostSecretMap)
				if err != nil {
					return err
				}

				if err = validateMtlsConfigWithDefaults(ing, listenerDefaults, listenerPort, listenerTLSConfigMap, listenerMtlsConfigMap); err != nil {
					return err
				}
			}
		}

		s.IngressState[ing.Name] = IngressState{
			Ports:       desiredPorts,
			BackendSets: desiredBackendSets,
			ClassName:   ingressClass.Name,
		}
	}
	s.IngressGroupState = IngressClassState{
		BackendSets:                     allBackendSets,
		BackendSetHealthCheckerMap:      bsHealthCheckerMap,
		BackendSetPolicyMap:             bsPolicyMap,
		BackendSetTLSConfigMap:          bsTLSConfigMap,
		BackendSetSessionPersistenceMap: bsSessionPersistenceMap,
		Listeners:                       allListeners,
		ListenerProtocolMap:             listenerProtocolMap,
		ListenerTLSConfigMap:            listenerTLSConfigMap,
		ListenerMtlsConfigMap:           listenerMtlsConfigMap,
		ListenerDefaultBsMap:            listenerDefaultBsMap,
	}

	klog.Infof("Ingress Group state %s, Ingress state %s", util.PrettyPrint(s.IngressGroupState), util.PrettyPrint(s.IngressState))
	klog.Infof("State build complete..")

	endBuildTime := util.GetCurrentTimeInUnixMillis()
	if s.metricsCollector != nil {
		s.metricsCollector.AddStateBuildTime(util.GetTimeDifferenceInSeconds(startBuildTime, endBuildTime))
	}
	return nil
}

func validateTlsConfig(ingress *networkingv1.Ingress, listenerPort int32, bsName string, host string, listenerTLSConfigMap map[int32]TlsConfig,
	bsTLSConfigMap map[string]TlsConfig, hostSecretMap map[string]string) error {
	return validateTlsConfigWithDefaults(ingress, v1beta1.ListenerConfig{}, util.GetIngressProtocol(ingress), listenerPort,
		bsName, host, listenerTLSConfigMap, bsTLSConfigMap, hostSecretMap)
}

func validateTlsConfigWithDefaults(ingress *networkingv1.Ingress, listenerDefaults v1beta1.ListenerConfig, protocol string,
	listenerPort int32, bsName string, host string, listenerTLSConfigMap map[int32]TlsConfig,
	bsTLSConfigMap map[string]TlsConfig, hostSecretMap map[string]string) error {
	bsTLSEnabled := util.GetBackendTlsEnabled(ingress)

	var incoming TlsConfig
	configured := false
	ingressConfigured := false
	secretName := ""
	if host != "" {
		secretName = hostSecretMap[host]
	}

	// Preserve the existing behavior that ignores Ingress TLS certificates and
	// spec.tls for TCP. A class-level certificate is still an intentional
	// listener default and may configure OCI's supported TLS-on-TCP mode.
	if protocol != util.ProtocolTCP {
		if certificateID, annotationConfigured := ingress.Annotations[util.IngressListenerTlsCertificateAnnotation]; annotationConfigured {
			incoming = TlsConfig{Type: ArtifactTypeCertificate, Artifact: certificateID}
			configured = true
			ingressConfigured = true
			if secretName != "" {
				if err := validatePortInUse(incoming, secretName, nil, listenerPort); err != nil {
					return errors.Wrap(err, "validating secrets")
				}
			}
		} else if secretName != "" {
			incoming = TlsConfig{Type: ArtifactTypeSecret, Artifact: secretName}
			configured = true
			ingressConfigured = true
		}
	}

	tlsExplicitlyDisabled := listenerTLSExplicitlyDisabled(listenerDefaults)
	if tlsExplicitlyDisabled && protocol == util.ProtocolHTTP2 && (!ingressConfigured || incoming.Artifact == "") {
		return fmt.Errorf(Http2RequiresTlsMessage, listenerPort)
	}
	if !configured && tlsExplicitlyDisabled {
		// Keep an explicit disabled value in shared-listener state. Absence means
		// that this Ingress did not configure TLS, while the empty certificate
		// sentinel must conflict with another Ingress that enables TLS on the
		// same listener port.
		incoming = TlsConfig{Type: ArtifactTypeCertificate, Artifact: ""}
		configured = true
	}
	if !configured && listenerDefaults.TLS != nil && listenerDefaults.TLS.CertificateId != nil {
		incoming = TlsConfig{
			Type:     ArtifactTypeCertificate,
			Artifact: strings.TrimSpace(*listenerDefaults.TLS.CertificateId),
		}
		configured = true
	}
	if !configured {
		return nil
	}

	if current, ok := listenerTLSConfigMap[listenerPort]; ok {
		var err error
		if incoming.Type == ArtifactTypeSecret {
			err = validatePortInUse(current, incoming.Artifact, nil, listenerPort)
		} else {
			certificateID := incoming.Artifact
			err = validatePortInUse(current, "", &certificateID, listenerPort)
		}
		if err != nil {
			return errors.Wrap(err, "validating listener TLS configuration")
		}
	}
	listenerTLSConfigMap[listenerPort] = incoming
	if ingressConfigured {
		updateBackendTlsStatus(bsTLSEnabled, bsTLSConfigMap, bsName, incoming)
	}
	return nil
}

func listenerTLSExplicitlyDisabled(listenerDefaults v1beta1.ListenerConfig) bool {
	return listenerDefaults.TLS != nil && listenerDefaults.TLS.Enabled != nil && !*listenerDefaults.TLS.Enabled
}

func updateBackendTlsStatus(bsTLSEnabled bool, bsTLSConfigMap map[string]TlsConfig, bsName string, config TlsConfig) {
	if bsTLSEnabled {
		bsTLSConfigMap[bsName] = config
	} else {
		config := TlsConfig{
			Type:     "",
			Artifact: "",
		}
		bsTLSConfigMap[bsName] = config
	}
}

func validateBackendSetHealthChecker(ingressResource *networkingv1.Ingress,
	bsHealthCheckerMap map[string]*ociloadbalancer.HealthCheckerDetails, bsName string) error {
	defaultHealthChecker := util.GetDefaultHeathChecker()
	healthChecker, err := util.GetHealthChecker(ingressResource)
	if err != nil {
		return err
	}
	healthCheckerCurrent, ok := bsHealthCheckerMap[bsName]
	if ok && !reflect.DeepEqual(healthChecker, defaultHealthChecker) && !reflect.DeepEqual(healthChecker, healthCheckerCurrent) {
		return fmt.Errorf(HealthCheckerConflictMessage, bsName)
	}
	bsHealthCheckerMap[bsName] = healthChecker
	return nil
}

func validateBackendSetPolicy(ingressResource *networkingv1.Ingress, bsPolicyMap map[string]string, bsName string) error {
	policy := util.GetIngressPolicy(ingressResource)

	policyCurrent, ok := bsPolicyMap[bsName]
	if ok && policyCurrent != policy {
		return fmt.Errorf(PolicyConflictMessage, bsName)
	}
	bsPolicyMap[bsName] = policy
	return nil
}

func validateBackendSetSessionPersistence(ingressResource *networkingv1.Ingress,
	bsPersistenceMap map[string]SessionPersistence, bsName string) error {
	appCookie, lbCookie, err := util.GetSessionPersistenceConfigs(ingressResource)
	if err != nil {
		return fmt.Errorf("invalid session persistence configuration on ingress %s/%s: %w", ingressResource.Namespace, ingressResource.Name, err)
	}

	// Ensure mutual exclusivity (only one or none)
	if appCookie != nil && lbCookie != nil {
		// Prefer LB cookie if both provided; log and continue
		return fmt.Errorf("Provide only one of LB cookie or App cookie config for %s.", bsName)
	}

	// If annotation is present but both configs are nil, treat as validation error
	if util.HasSessionPersistenceAnnotation(ingressResource) && appCookie == nil && lbCookie == nil {
		return fmt.Errorf(SessionPersistenceEmptyMessage, bsName)
	}

	incoming := SessionPersistence{AppCookie: appCookie, LbCookie: lbCookie}

	current, ok := bsPersistenceMap[bsName]
	if ok {
		// Reconcile conflicts instead of erroring out
		if !reflect.DeepEqual(current, incoming) {
			// If either side has lbCookie, prefer lbCookie (LB-managed persistence)
			if current.LbCookie != nil || incoming.LbCookie != nil {
				// If current already lbCookie, keep it; else adopt incoming lbCookie
				if current.LbCookie != nil {
					klog.Warningf("session persistence conflict for %s; keeping existing lbCookie configuration", bsName)
					// keep current as-is
				} else {
					klog.Warningf("session persistence conflict for %s; adopting lbCookie configuration from ingress %s", bsName, ingressResource.Name)
					current = SessionPersistence{LbCookie: incoming.LbCookie}
				}
			} else if current.AppCookie != nil || incoming.AppCookie != nil {
				// Both sides appCookie but may differ on cookieName; keep existing to avoid churn
				if current.AppCookie != nil {
					klog.Warningf("session persistence conflict (appCookie) for %s; keeping existing configuration", bsName)
					// keep current
				} else {
					klog.Warningf("session persistence conflict (appCookie) for %s; adopting configuration from ingress %s", bsName, ingressResource.Name)
					current = SessionPersistence{AppCookie: incoming.AppCookie}
				}
			} else {
				// Both nil or one nil and other nil: end up nil
				current = SessionPersistence{}
			}
			bsPersistenceMap[bsName] = current
			return nil
		}
		// No change; keep current
		bsPersistenceMap[bsName] = current
		return nil
	}

	// First writer wins
	bsPersistenceMap[bsName] = incoming
	return nil
}

func validateListenerProtocol(ingressResource *networkingv1.Ingress, listenerProtocolMap map[int32]string, listenerPort int32) error {
	return validateListenerProtocolWithDefaults(ingressResource, v1beta1.ListenerConfig{}, listenerProtocolMap, listenerPort)
}

func validateListenerProtocolWithDefaults(ingressResource *networkingv1.Ingress, listenerDefaults v1beta1.ListenerConfig,
	listenerProtocolMap map[int32]string, listenerPort int32) error {
	protocol := util.DetermineListenerProtocol(ingressResource, listenerDefaults)

	protocolCurrent, ok := listenerProtocolMap[listenerPort]
	if ok && protocolCurrent != protocol {
		return fmt.Errorf(ProtocolConflictMessage, listenerPort)
	}
	listenerProtocolMap[listenerPort] = protocol
	return nil
}

// backendSetName is ignored if ingress protocol is not TCP, uses default_ingress in that scenario
func validateListenerDefaultBackendSet(ingressResource *networkingv1.Ingress,
	listenerDefaultBsMap map[int32]string, listenerPort int32, backendSetName string) error {
	return validateListenerDefaultBackendSetForProtocol(util.GetIngressProtocol(ingressResource), listenerDefaultBsMap,
		listenerPort, backendSetName)
}

func validateListenerDefaultBackendSetForProtocol(protocol string, listenerDefaultBsMap map[int32]string,
	listenerPort int32, backendSetName string) error {
	if protocol != util.ProtocolTCP {
		backendSetName = util.DefaultBackendSetName
	}

	defaultBackendSetCurrent, ok := listenerDefaultBsMap[listenerPort]
	if ok && defaultBackendSetCurrent != backendSetName {
		return fmt.Errorf(DefaultBackendSetConflictMessage, listenerPort)
	}
	listenerDefaultBsMap[listenerPort] = backendSetName
	return nil
}

func (s *StateStore) GetBackendSetHealthChecker(bsName string) *ociloadbalancer.HealthCheckerDetails {
	return s.IngressGroupState.BackendSetHealthCheckerMap[bsName]
}

func (s *StateStore) GetBackendSetPolicy(bsName string) string {
	return s.IngressGroupState.BackendSetPolicyMap[bsName]
}

func (s *StateStore) GetIngressBackendSets(ingressName string) sets.String {
	ingress, ok := s.IngressState[ingressName]
	if ok {
		return ingress.BackendSets
	}
	return nil
}

func (s *StateStore) GetIngressPorts(ingressName string) sets.Int32 {
	ingress, ok := s.IngressState[ingressName]
	if ok {
		return ingress.Ports
	}
	return nil
}

func (s *StateStore) GetListenerProtocol(listenerPort int32) string {
	return s.IngressGroupState.ListenerProtocolMap[listenerPort]
}

func (s *StateStore) GetListenerDefaultBackendSet(listenerPort int32) string {
	return s.IngressGroupState.ListenerDefaultBsMap[listenerPort]
}

func (s *StateStore) GetTLSConfigForListener(port int32) (string, string) {
	portTLSConfig, ok := s.IngressGroupState.ListenerTLSConfigMap[port]
	if ok {
		return portTLSConfig.Artifact, portTLSConfig.Type
	}
	return "", ""
}

func (s *StateStore) GetMtlsConfigForListener(port int32) MtlsConfig {
	return s.IngressGroupState.ListenerMtlsConfigMap[port]
}

func (s *StateStore) GetTLSConfigForBackendSet(bsName string) (string, string) {
	bsTLSConfig, ok := s.IngressGroupState.BackendSetTLSConfigMap[bsName]
	if ok {
		return bsTLSConfig.Artifact, bsTLSConfig.Type
	}
	return "", ""
}

func (s *StateStore) GetBackendSetSessionPersistence(bsName string) (*ociloadbalancer.SessionPersistenceConfigurationDetails, *ociloadbalancer.LbCookieSessionPersistenceConfigurationDetails) {
	p, ok := s.IngressGroupState.BackendSetSessionPersistenceMap[bsName]
	if ok {
		return p.AppCookie, p.LbCookie
	}
	return nil, nil
}

func (s *StateStore) GetAllBackendSetForIngressClass() sets.String {
	return s.IngressGroupState.BackendSets
}

func (s *StateStore) GetAllListenersForIngressClass() sets.Int32 {
	return s.IngressGroupState.Listeners
}

func validatePortInUse(listenerTLSConfig TlsConfig, secretName string, certificateId *string, servicePort int32) error {
	existing := listenerTLSConfig.Artifact
	artifactType := listenerTLSConfig.Type
	if (artifactType == ArtifactTypeSecret && certificateId != nil) ||
		(artifactType == ArtifactTypeCertificate && secretName != "") ||
		(artifactType == ArtifactTypeSecret && existing != "" && existing != secretName) ||
		(artifactType == ArtifactTypeCertificate && certificateId != nil && existing != *certificateId) {
		return fmt.Errorf(PortConflictMessage, servicePort)
	}
	return nil
}

func validateMtlsConfig(ingress *networkingv1.Ingress, listenerPort int32, listenerTLSConfigMap map[int32]TlsConfig, listenerMtlsConfigMap map[int32]MtlsConfig) error {
	return validateMtlsConfigWithDefaults(ingress, v1beta1.ListenerConfig{}, listenerPort, listenerTLSConfigMap,
		listenerMtlsConfigMap)
}

func validateMtlsConfigWithDefaults(ingress *networkingv1.Ingress, listenerDefaults v1beta1.ListenerConfig,
	listenerPort int32, listenerTLSConfigMap map[int32]TlsConfig, listenerMtlsConfigMap map[int32]MtlsConfig) error {
	var parsed *util.ListenerMtlsConfig
	var err error
	if ingress != nil && ingress.Annotations != nil {
		if _, configured := ingress.Annotations[util.IngressListenerMtlsConfigAnnotation]; configured {
			parsed, err = util.GetListenerMtlsConfig(ingress)
		} else {
			parsed, err = getEffectiveListenerMtlsDefault(listenerDefaults, listenerPort, listenerTLSConfigMap)
		}
	} else {
		parsed, err = getEffectiveListenerMtlsDefault(listenerDefaults, listenerPort, listenerTLSConfigMap)
	}
	if err != nil {
		return fmt.Errorf("validation failure: listener port %d has invalid mTLS configuration: %w", listenerPort, err)
	}

	incoming := MtlsConfig{}
	if parsed != nil && parsed.Enabled {
		incoming = MtlsConfig{
			TrustedCertificateAuthorityIds: parsed.TrustedCertificateAuthorityIds,
			VerifyDepth:                    parsed.VerifyDepth,
		}
	}
	if len(incoming.TrustedCertificateAuthorityIds) > 0 {
		if tlsConfig, ok := listenerTLSConfigMap[listenerPort]; !ok || tlsConfig.Artifact == "" {
			return fmt.Errorf(MtlsRequiresTlsMessage, listenerPort)
		}
	}
	current, configured := listenerMtlsConfigMap[listenerPort]
	if configured && !reflect.DeepEqual(current, incoming) {
		return fmt.Errorf(MtlsConflictMessage, listenerPort)
	}
	listenerMtlsConfigMap[listenerPort] = incoming
	return nil
}

func getEffectiveListenerMtlsDefault(listenerDefaults v1beta1.ListenerConfig, listenerPort int32,
	listenerTLSConfigMap map[int32]TlsConfig) (*util.ListenerMtlsConfig, error) {
	if listenerTLSExplicitlyDisabled(listenerDefaults) {
		if tlsConfig, configured := listenerTLSConfigMap[listenerPort]; !configured || tlsConfig.Artifact == "" {
			// Disabling the whole inherited TLS block also makes its inherited
			// client-authentication settings dormant. An explicit Ingress mTLS
			// annotation is parsed separately and still requires effective TLS.
			return &util.ListenerMtlsConfig{Enabled: false}, nil
		}
	}
	return util.GetListenerMtlsDefault(listenerDefaults)
}
