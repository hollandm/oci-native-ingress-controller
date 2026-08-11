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
	"context"
	"fmt"
	"testing"

	. "github.com/onsi/gomega"
	"github.com/oracle/oci-go-sdk/v65/common"
	"github.com/oracle/oci-go-sdk/v65/loadbalancer"
	"github.com/oracle/oci-native-ingress-controller/api/v1beta1"
	"github.com/oracle/oci-native-ingress-controller/pkg/util"
	v1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/client-go/informers"
	fakeclientset "k8s.io/client-go/kubernetes/fake"
	corelisters "k8s.io/client-go/listers/core/v1"
	networkinglisters "k8s.io/client-go/listers/networking/v1"
	"k8s.io/client-go/tools/cache"
)

const (
	TlsConfigValidationsFilePath              = "validate-tls-config.yaml"
	HealthCheckerConfigValidationsFilePath    = "validate-hc-config.yaml"
	BackendSetPolicyConfigValidationsFilePath = "validate-bs-policy-config.yaml"
	ListenerProtocolConfigValidationsFilePath = "validate-listener-protocol-config.yaml"
	TestIngressStateFilePath                  = "test-ingress-state.yaml"
	TestIngressStateWithPortNameFilePath      = "test-ingress-state_withportname.yaml"
	TestIngressStateWithNamedClassesFilePath  = "test-ingress-state_withnamedclasses.yaml"
	TestSslTerminationAtLb                    = "test-ssl-termination-lb.yaml"
	DefaultBackendSetValidationsFilePath      = "validate-default-backend-set.yaml"
)

func setUp(ctx context.Context, ingressClassList *networkingv1.IngressClassList, ingressList *networkingv1.IngressList, testService *v1.ServiceList) (networkinglisters.IngressClassLister, networkinglisters.IngressLister, corelisters.ServiceLister) {
	client := fakeclientset.NewSimpleClientset()

	action := "list"
	util.UpdateFakeClientCall(client, action, "ingressclasses", ingressClassList)
	util.UpdateFakeClientCall(client, action, "ingresses", ingressList)
	util.UpdateFakeClientCall(client, action, "services", testService)

	informerFactory := informers.NewSharedInformerFactory(client, 0)
	ingressClassInformer := informerFactory.Networking().V1().IngressClasses()
	ingressClassLister := ingressClassInformer.Lister()

	ingressInformer := informerFactory.Networking().V1().Ingresses()
	ingressLister := ingressInformer.Lister()

	serviceInformer := informerFactory.Core().V1().Services()
	serviceLister := serviceInformer.Lister()

	informerFactory.Start(ctx.Done())
	cache.WaitForCacheSync(ctx.Done(), ingressClassInformer.Informer().HasSynced)
	cache.WaitForCacheSync(ctx.Done(), ingressInformer.Informer().HasSynced)
	cache.WaitForCacheSync(ctx.Done(), serviceInformer.Informer().HasSynced)
	return ingressClassLister, ingressLister, serviceLister
}

func TestListenerWithDifferentSecrets(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(TlsConfigValidationsFilePath)
	testService := util.GetServiceListResource("default", "tls-test", 943)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).NotTo(BeNil())
	Expect(err.Error()).Should(ContainSubstring(fmt.Sprintf(PortConflictMessage, 943)))
}

func TestValidateMtlsConfig(t *testing.T) {
	RegisterTestingT(t)
	listenerTLSConfigMap := map[int32]TlsConfig{443: {Type: ArtifactTypeCertificate, Artifact: "server-certificate"}}
	listenerMtlsConfigMap := map[int32]MtlsConfig{}
	ingress := &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{
		util.IngressListenerMtlsConfigAnnotation: `{"trustedCertificateAuthorityIds":["client-ca-one","client-ca-two"]}`,
	}}}

	Expect(validateMtlsConfig(ingress, 443, listenerTLSConfigMap, listenerMtlsConfigMap)).To(Succeed())
	Expect(listenerMtlsConfigMap[443].TrustedCertificateAuthorityIds).To(Equal([]string{"client-ca-one", "client-ca-two"}))
	Expect(listenerMtlsConfigMap[443].VerifyDepth).To(Equal(util.DefaultListenerMtlsVerifyDepth))

	ingress.Annotations[util.IngressListenerMtlsConfigAnnotation] = `{"trustedCertificateAuthorityIds":["client-ca-two","client-ca-one"]}`
	Expect(validateMtlsConfig(ingress, 443, listenerTLSConfigMap, listenerMtlsConfigMap)).To(Succeed())

	ingress.Annotations[util.IngressListenerMtlsConfigAnnotation] = `{"trustedCertificateAuthorityIds":["client-ca-one","client-ca-two"],"verifyDepth":2}`
	err := validateMtlsConfig(ingress, 443, listenerTLSConfigMap, listenerMtlsConfigMap)
	Expect(err).To(MatchError(fmt.Sprintf(MtlsConflictMessage, 443)))

	customDepthConfigMap := map[int32]MtlsConfig{}
	Expect(validateMtlsConfig(ingress, 443, listenerTLSConfigMap, customDepthConfigMap)).To(Succeed())
	Expect(customDepthConfigMap[443].VerifyDepth).To(Equal(2))

	ingress.Annotations[util.IngressListenerMtlsConfigAnnotation] = `{"trustedCertificateAuthorityIds":["different-client-ca"],"verifyDepth":2}`
	err = validateMtlsConfig(ingress, 443, listenerTLSConfigMap, customDepthConfigMap)
	Expect(err).To(MatchError(fmt.Sprintf(MtlsConflictMessage, 443)))

	ingress.Annotations[util.IngressListenerMtlsConfigAnnotation] = `not-json`
	err = validateMtlsConfig(ingress, 443, listenerTLSConfigMap, map[int32]MtlsConfig{})
	Expect(err).To(MatchError(ContainSubstring("invalid mTLS configuration")))

	ingress.Annotations[util.IngressListenerMtlsConfigAnnotation] = `{}`
	Expect(validateMtlsConfig(ingress, 443, listenerTLSConfigMap, map[int32]MtlsConfig{})).To(MatchError(ContainSubstring("at least one value in trustedCertificateAuthorityIds")))

	ingress.Annotations[util.IngressListenerMtlsConfigAnnotation] = `{"trustedCertificateAuthorityIds":["client-ca"]}`
	Expect(validateMtlsConfig(ingress, 8443, listenerTLSConfigMap, map[int32]MtlsConfig{})).To(MatchError(fmt.Sprintf(MtlsRequiresTlsMessage, 8443)))

	ingress.Annotations[util.IngressListenerMtlsConfigAnnotation] = `{"enabled":false}`
	disabledConfigMap := map[int32]MtlsConfig{}
	Expect(validateMtlsConfig(ingress, 443, listenerTLSConfigMap, disabledConfigMap)).To(Succeed())
	Expect(disabledConfigMap[443]).To(Equal(MtlsConfig{}))
}

func TestBuildStateAppliesGlobalAndPortListenerDefaultsWithoutSelectingPort(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()
	ingress := makeIngress("listener-defaults", nil, "listener-defaults", 8080)
	ingressList := &networkingv1.IngressList{Items: []networkingv1.Ingress{ingress}}
	services := util.GetServiceListResource("default", "listener-defaults", 8080)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, services)

	certificateID := "class-certificate"
	verifyDepth := int32(2)
	parameters := &v1beta1.IngressClassParameters{Spec: v1beta1.IngressClassParametersSpec{
		ListenerDefaults: &v1beta1.ListenerConfig{
			Protocol: util.ProtocolHTTP,
			TLS: &v1beta1.ListenerTLSConfig{
				CertificateId: &certificateID,
				ClientAuthentication: &v1beta1.ListenerClientAuthenticationConfig{
					TrustedCertificateAuthorityIds: []string{"client-ca-two", "client-ca-one"},
				},
			},
		},
		ListenerPortDefaults: []v1beta1.ListenerPortDefault{{
			Port: 8080,
			ListenerConfig: v1beta1.ListenerConfig{
				Protocol: util.ProtocolHTTP2,
				TLS: &v1beta1.ListenerTLSConfig{ClientAuthentication: &v1beta1.ListenerClientAuthenticationConfig{
					VerifyDepth: &verifyDepth,
				}},
			},
		}},
	}}

	stateStore := NewStateStoreWithIngressClassParameters(ingressClassLister, ingressLister, serviceLister, parameters, nil)
	Expect(stateStore.BuildState(&ingressClassList.Items[0])).To(Succeed())
	Expect(stateStore.GetAllListenersForIngressClass()).To(Equal(sets.NewInt32(8080)))
	Expect(stateStore.GetListenerProtocol(8080)).To(Equal(util.ProtocolHTTP2))
	artifact, artifactType := stateStore.GetTLSConfigForListener(8080)
	Expect(artifact).To(Equal(certificateID))
	Expect(artifactType).To(Equal(ArtifactTypeCertificate))
	Expect(stateStore.GetMtlsConfigForListener(8080)).To(Equal(MtlsConfig{
		TrustedCertificateAuthorityIds: []string{"client-ca-one", "client-ca-two"},
		VerifyDepth:                    2,
	}))
	Expect(stateStore.IngressGroupState.BackendSetTLSConfigMap).To(BeEmpty(),
		"listener certificate defaults must not configure backend-set TLS")
}

func TestBuildStateIngressTLSAndMtlsOverrideClassDefaults(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()
	ingress := makeIngress("listener-overrides", map[string]string{
		util.IngressProtocolAnnotation:           util.ProtocolHTTP,
		util.IngressListenerMtlsConfigAnnotation: `{"enabled":false}`,
	}, "listener-overrides", 8443)
	ingress.Spec.Rules[0].Host = "api.example.com"
	ingress.Spec.TLS = []networkingv1.IngressTLS{{
		Hosts:      []string{"api.example.com"},
		SecretName: "ingress-secret",
	}}
	ingressList := &networkingv1.IngressList{Items: []networkingv1.Ingress{ingress}}
	services := util.GetServiceListResource("default", "listener-overrides", 8443)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, services)

	certificateID := "class-certificate"
	parameters := &v1beta1.IngressClassParameters{Spec: v1beta1.IngressClassParametersSpec{
		ListenerDefaults: &v1beta1.ListenerConfig{
			Protocol: util.ProtocolHTTP2,
			TLS: &v1beta1.ListenerTLSConfig{
				CertificateId: &certificateID,
				ClientAuthentication: &v1beta1.ListenerClientAuthenticationConfig{
					TrustedCertificateAuthorityIds: []string{"class-client-ca"},
				},
			},
		},
	}}

	stateStore := NewStateStoreWithIngressClassParameters(ingressClassLister, ingressLister, serviceLister, parameters, nil)
	Expect(stateStore.BuildState(&ingressClassList.Items[0])).To(Succeed())
	Expect(stateStore.GetListenerProtocol(8443)).To(Equal(util.ProtocolHTTP))
	artifact, artifactType := stateStore.GetTLSConfigForListener(8443)
	Expect(artifact).To(Equal("ingress-secret"))
	Expect(artifactType).To(Equal(ArtifactTypeSecret))
	Expect(stateStore.GetMtlsConfigForListener(8443)).To(Equal(MtlsConfig{}))
	backendSetName := util.GenerateBackendSetName("default", "listener-overrides", 8443)
	backendArtifact, backendArtifactType := stateStore.GetTLSConfigForBackendSet(backendSetName)
	Expect(backendArtifact).To(Equal("ingress-secret"))
	Expect(backendArtifactType).To(Equal(ArtifactTypeSecret))
}

func TestBuildStateIngressPartialOverridesPreserveListenerDefaults(t *testing.T) {
	tests := []struct {
		name         string
		annotations  map[string]string
		wantProtocol string
		wantArtifact string
		wantMtls     MtlsConfig
	}{
		{
			name: "protocol only",
			annotations: map[string]string{
				util.IngressProtocolAnnotation: util.ProtocolHTTP,
			},
			wantProtocol: util.ProtocolHTTP,
			wantArtifact: "class-certificate",
			wantMtls:     MtlsConfig{TrustedCertificateAuthorityIds: []string{"class-client-ca"}, VerifyDepth: 2},
		},
		{
			name: "certificate only",
			annotations: map[string]string{
				util.IngressListenerTlsCertificateAnnotation: "ingress-certificate",
			},
			wantProtocol: util.ProtocolHTTP2,
			wantArtifact: "ingress-certificate",
			wantMtls:     MtlsConfig{TrustedCertificateAuthorityIds: []string{"class-client-ca"}, VerifyDepth: 2},
		},
		{
			name: "mTLS only",
			annotations: map[string]string{
				util.IngressListenerMtlsConfigAnnotation: `{"trustedCertificateAuthorityIds":["ingress-client-ca"],"verifyDepth":1}`,
			},
			wantProtocol: util.ProtocolHTTP2,
			wantArtifact: "class-certificate",
			wantMtls:     MtlsConfig{TrustedCertificateAuthorityIds: []string{"ingress-client-ca"}, VerifyDepth: 1},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			g := NewWithT(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			ingressClassList := util.GetIngressClassList()
			ingress := makeIngress("partial-listener-override", test.annotations, "partial-listener-override", 8443)
			ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList,
				&networkingv1.IngressList{Items: []networkingv1.Ingress{ingress}},
				util.GetServiceListResource("default", "partial-listener-override", 8443))

			stateStore := NewStateStoreWithIngressClassParameters(ingressClassLister, ingressLister, serviceLister,
				listenerDefaultsForTest(8443), nil)
			g.Expect(stateStore.BuildState(&ingressClassList.Items[0])).To(Succeed())
			g.Expect(stateStore.GetListenerProtocol(8443)).To(Equal(test.wantProtocol))
			artifact, _ := stateStore.GetTLSConfigForListener(8443)
			g.Expect(artifact).To(Equal(test.wantArtifact))
			g.Expect(stateStore.GetMtlsConfigForListener(8443)).To(Equal(test.wantMtls))
		})
	}
}

func TestBuildStateMatchingPortDefaultsDisableInheritedTLSAndMtls(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()
	ingress := makeIngress("cleared-listener-defaults", nil, "cleared-listener-defaults", 8443)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList,
		&networkingv1.IngressList{Items: []networkingv1.Ingress{ingress}},
		util.GetServiceListResource("default", "cleared-listener-defaults", 8443))

	parameters := listenerDefaultsForTest(8443)
	disabled := false
	parameters.Spec.ListenerPortDefaults[0].Protocol = util.ProtocolHTTP
	parameters.Spec.ListenerPortDefaults[0].TLS.Enabled = &disabled

	stateStore := NewStateStoreWithIngressClassParameters(ingressClassLister, ingressLister, serviceLister, parameters, nil)
	Expect(stateStore.BuildState(&ingressClassList.Items[0])).To(Succeed())
	artifact, artifactType := stateStore.GetTLSConfigForListener(8443)
	Expect(artifact).To(BeEmpty())
	Expect(artifactType).To(Equal(ArtifactTypeCertificate),
		"an explicit disabled sentinel must remain distinguishable from unspecified TLS")
	Expect(stateStore.GetMtlsConfigForListener(8443)).To(Equal(MtlsConfig{}))
}

func TestBuildStateRejectsHTTP2WithTLSExplicitlyDisabled(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()
	ingress := makeIngress("http2-disabled-tls", nil, "http2-disabled-tls", 8443)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList,
		&networkingv1.IngressList{Items: []networkingv1.Ingress{ingress}},
		util.GetServiceListResource("default", "http2-disabled-tls", 8443))

	parameters := listenerDefaultsForTest(8443)
	disabled := false
	parameters.Spec.ListenerPortDefaults[0].TLS.Enabled = &disabled

	stateStore := NewStateStoreWithIngressClassParameters(ingressClassLister, ingressLister, serviceLister, parameters, nil)
	Expect(stateStore.BuildState(&ingressClassList.Items[0])).To(MatchError(fmt.Sprintf(Http2RequiresTlsMessage, 8443)))
}

func TestBuildStateLegacyEmptyFieldsStillClearInheritedTLSAndMtls(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()
	ingress := makeIngress("legacy-cleared-listener-defaults", nil, "legacy-cleared-listener-defaults", 8443)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList,
		&networkingv1.IngressList{Items: []networkingv1.Ingress{ingress}},
		util.GetServiceListResource("default", "legacy-cleared-listener-defaults", 8443))

	parameters := listenerDefaultsForTest(8443)
	emptyCertificateID := ""
	disabled := false
	parameters.Spec.ListenerPortDefaults[0].TLS.CertificateId = &emptyCertificateID
	parameters.Spec.ListenerPortDefaults[0].TLS.ClientAuthentication.Enabled = &disabled
	parameters.Spec.ListenerPortDefaults[0].TLS.ClientAuthentication.TrustedCertificateAuthorityIds = []string{}

	stateStore := NewStateStoreWithIngressClassParameters(ingressClassLister, ingressLister, serviceLister, parameters, nil)
	Expect(stateStore.BuildState(&ingressClassList.Items[0])).To(Succeed())
	artifact, artifactType := stateStore.GetTLSConfigForListener(8443)
	Expect(artifact).To(BeEmpty())
	Expect(artifactType).To(Equal(ArtifactTypeCertificate))
	Expect(stateStore.GetMtlsConfigForListener(8443)).To(Equal(MtlsConfig{}))
}

func TestBuildStatePortDefaultReenablesGlobalTLS(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()
	ingress := makeIngress("re-enabled-listener-defaults", nil, "re-enabled-listener-defaults", 8443)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList,
		&networkingv1.IngressList{Items: []networkingv1.Ingress{ingress}},
		util.GetServiceListResource("default", "re-enabled-listener-defaults", 8443))

	parameters := listenerDefaultsForTest(8443)
	disabled := false
	enabled := true
	parameters.Spec.ListenerDefaults.TLS.Enabled = &disabled
	parameters.Spec.ListenerPortDefaults[0].TLS.Enabled = &enabled

	stateStore := NewStateStoreWithIngressClassParameters(ingressClassLister, ingressLister, serviceLister, parameters, nil)
	Expect(stateStore.BuildState(&ingressClassList.Items[0])).To(Succeed())
	artifact, artifactType := stateStore.GetTLSConfigForListener(8443)
	Expect(artifact).To(Equal("class-certificate"))
	Expect(artifactType).To(Equal(ArtifactTypeCertificate))
	Expect(stateStore.GetMtlsConfigForListener(8443)).To(Equal(MtlsConfig{
		TrustedCertificateAuthorityIds: []string{"class-client-ca"},
		VerifyDepth:                    2,
	}))
}

func TestBuildStateIngressTLSOverridesDisabledClassDefault(t *testing.T) {
	tests := []struct {
		name             string
		configureIngress func(*networkingv1.Ingress)
		wantArtifact     string
		wantArtifactType string
	}{
		{
			name: "certificate annotation",
			configureIngress: func(ingress *networkingv1.Ingress) {
				ingress.Annotations = map[string]string{
					util.IngressListenerTlsCertificateAnnotation: "ingress-certificate",
				}
			},
			wantArtifact:     "ingress-certificate",
			wantArtifactType: ArtifactTypeCertificate,
		},
		{
			name: "spec TLS secret",
			configureIngress: func(ingress *networkingv1.Ingress) {
				ingress.Spec.Rules[0].Host = "api.example.com"
				ingress.Spec.TLS = []networkingv1.IngressTLS{{
					Hosts:      []string{"api.example.com"},
					SecretName: "ingress-secret",
				}}
			},
			wantArtifact:     "ingress-secret",
			wantArtifactType: ArtifactTypeSecret,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			g := NewWithT(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			ingressClassList := util.GetIngressClassList()
			ingress := makeIngress("ingress-tls-reenable", nil, "ingress-tls-reenable", 8443)
			test.configureIngress(&ingress)
			ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList,
				&networkingv1.IngressList{Items: []networkingv1.Ingress{ingress}},
				util.GetServiceListResource("default", "ingress-tls-reenable", 8443))

			parameters := listenerDefaultsForTest(8443)
			disabled := false
			parameters.Spec.ListenerDefaults.TLS.Enabled = &disabled

			stateStore := NewStateStoreWithIngressClassParameters(ingressClassLister, ingressLister, serviceLister, parameters, nil)
			g.Expect(stateStore.BuildState(&ingressClassList.Items[0])).To(Succeed())
			artifact, artifactType := stateStore.GetTLSConfigForListener(8443)
			g.Expect(artifact).To(Equal(test.wantArtifact))
			g.Expect(artifactType).To(Equal(test.wantArtifactType))
			g.Expect(stateStore.GetMtlsConfigForListener(8443)).To(Equal(MtlsConfig{
				TrustedCertificateAuthorityIds: []string{"class-client-ca"},
				VerifyDepth:                    2,
			}), "explicit Ingress TLS should make inherited class mTLS effective")
		})
	}
}

func TestDisabledTLSDefaultSharedPortCompatibility(t *testing.T) {
	disabled := false
	listenerDefaults := v1beta1.ListenerConfig{TLS: &v1beta1.ListenerTLSConfig{Enabled: &disabled}}
	type tlsValidationInput struct {
		ingress       *networkingv1.Ingress
		host          string
		hostSecretMap map[string]string
	}
	disabledInput := tlsValidationInput{
		ingress:       &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{}}},
		hostSecretMap: map[string]string{},
	}
	certificateInput := tlsValidationInput{
		ingress: &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{
			util.IngressListenerTlsCertificateAnnotation: "ingress-certificate",
		}}},
		hostSecretMap: map[string]string{},
	}
	secretInput := tlsValidationInput{
		ingress:       &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{}}},
		host:          "api.example.com",
		hostSecretMap: map[string]string{"api.example.com": "ingress-secret"},
	}

	tests := []struct {
		name         string
		first        tlsValidationInput
		second       tlsValidationInput
		wantConflict bool
	}{
		{name: "disabled then certificate", first: disabledInput, second: certificateInput, wantConflict: true},
		{name: "certificate then disabled", first: certificateInput, second: disabledInput, wantConflict: true},
		{name: "disabled then secret", first: disabledInput, second: secretInput, wantConflict: true},
		{name: "secret then disabled", first: secretInput, second: disabledInput, wantConflict: true},
		{name: "both disabled", first: disabledInput, second: disabledInput},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			g := NewWithT(t)
			listenerTLSConfigMap := map[int32]TlsConfig{}
			backendTLSConfigMap := map[string]TlsConfig{}
			g.Expect(validateTlsConfigWithDefaults(test.first.ingress, listenerDefaults, util.ProtocolHTTP, 8443,
				"first", test.first.host, listenerTLSConfigMap, backendTLSConfigMap, test.first.hostSecretMap)).To(Succeed())
			err := validateTlsConfigWithDefaults(test.second.ingress, listenerDefaults, util.ProtocolHTTP, 8443,
				"second", test.second.host, listenerTLSConfigMap, backendTLSConfigMap, test.second.hostSecretMap)
			if test.wantConflict {
				g.Expect(err).To(MatchError(ContainSubstring(fmt.Sprintf(PortConflictMessage, 8443))))
			} else {
				g.Expect(err).NotTo(HaveOccurred())
			}
		})
	}
}

func TestExplicitIngressMtlsStillRequiresTLSWhenClassDefaultDisablesIt(t *testing.T) {
	RegisterTestingT(t)
	disabled := false
	listenerDefaults := v1beta1.ListenerConfig{TLS: &v1beta1.ListenerTLSConfig{Enabled: &disabled}}
	ingress := &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{
		util.IngressListenerMtlsConfigAnnotation: `{"trustedCertificateAuthorityIds":["client-ca"]}`,
	}}}
	listenerTLSConfigMap := map[int32]TlsConfig{}
	Expect(validateTlsConfigWithDefaults(ingress, listenerDefaults, util.ProtocolHTTP, 8443,
		"backend", "", listenerTLSConfigMap, map[string]TlsConfig{}, map[string]string{})).To(Succeed())
	Expect(validateMtlsConfigWithDefaults(ingress, listenerDefaults, 8443, listenerTLSConfigMap,
		map[int32]MtlsConfig{})).To(MatchError(fmt.Sprintf(MtlsRequiresTlsMessage, 8443)))
}

func TestBuildStateSharedPortDefaultsAgreeOrConflictWithIngressOverrides(t *testing.T) {
	tests := []struct {
		name        string
		annotations map[string]string
		wantError   string
	}{
		{
			name: "certificate agrees",
			annotations: map[string]string{
				util.IngressListenerTlsCertificateAnnotation: "class-certificate",
			},
		},
		{
			name: "certificate conflicts",
			annotations: map[string]string{
				util.IngressListenerTlsCertificateAnnotation: "other-certificate",
			},
			wantError: fmt.Sprintf(PortConflictMessage, 8443),
		},
		{
			name: "mTLS agrees",
			annotations: map[string]string{
				util.IngressListenerMtlsConfigAnnotation: `{"trustedCertificateAuthorityIds":["class-client-ca"],"verifyDepth":2}`,
			},
		},
		{
			name: "mTLS conflicts",
			annotations: map[string]string{
				util.IngressListenerMtlsConfigAnnotation: `{"enabled":false}`,
			},
			wantError: fmt.Sprintf(MtlsConflictMessage, 8443),
		},
		{
			name: "protocol agrees",
			annotations: map[string]string{
				util.IngressProtocolAnnotation: util.ProtocolHTTP2,
			},
		},
		{
			name: "protocol conflicts",
			annotations: map[string]string{
				util.IngressProtocolAnnotation: util.ProtocolHTTP,
			},
			wantError: fmt.Sprintf(ProtocolConflictMessage, 8443),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			g := NewWithT(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			ingressClassList := util.GetIngressClassList()
			ingresses := &networkingv1.IngressList{Items: []networkingv1.Ingress{
				makeIngress("inherited-listener-defaults", nil, "shared-listener-defaults", 8443),
				makeIngress("explicit-listener-overrides", test.annotations, "shared-listener-defaults", 8443),
			}}
			ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingresses,
				util.GetServiceListResource("default", "shared-listener-defaults", 8443))

			stateStore := NewStateStoreWithIngressClassParameters(ingressClassLister, ingressLister, serviceLister,
				listenerDefaultsForTest(8443), nil)
			err := stateStore.BuildState(&ingressClassList.Items[0])
			if test.wantError == "" {
				g.Expect(err).To(Succeed())
			} else {
				g.Expect(err).To(MatchError(ContainSubstring(test.wantError)))
			}
		})
	}
}

func listenerDefaultsForTest(port int32) *v1beta1.IngressClassParameters {
	certificateID := "class-certificate"
	globalVerifyDepth := int32(3)
	portVerifyDepth := int32(2)
	return &v1beta1.IngressClassParameters{Spec: v1beta1.IngressClassParametersSpec{
		ListenerDefaults: &v1beta1.ListenerConfig{
			Protocol: util.ProtocolHTTP,
			TLS: &v1beta1.ListenerTLSConfig{
				CertificateId: &certificateID,
				ClientAuthentication: &v1beta1.ListenerClientAuthenticationConfig{
					TrustedCertificateAuthorityIds: []string{"class-client-ca"},
					VerifyDepth:                    &globalVerifyDepth,
				},
			},
		},
		ListenerPortDefaults: []v1beta1.ListenerPortDefault{{
			Port: port,
			ListenerConfig: v1beta1.ListenerConfig{
				Protocol: util.ProtocolHTTP2,
				TLS: &v1beta1.ListenerTLSConfig{ClientAuthentication: &v1beta1.ListenerClientAuthenticationConfig{
					VerifyDepth: &portVerifyDepth,
				}},
			},
		}},
	}}
}

func TestBuildStateUnusedPortDefaultsDoNotCreateListeners(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()
	ingress := makeIngress("unused-listener-default", nil, "unused-listener-default", 8080)
	ingressList := &networkingv1.IngressList{Items: []networkingv1.Ingress{ingress}}
	services := util.GetServiceListResource("default", "unused-listener-default", 8080)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, services)

	certificateID := "unused-certificate"
	parameters := &v1beta1.IngressClassParameters{Spec: v1beta1.IngressClassParametersSpec{
		ListenerPortDefaults: []v1beta1.ListenerPortDefault{{
			Port: 443,
			ListenerConfig: v1beta1.ListenerConfig{TLS: &v1beta1.ListenerTLSConfig{
				CertificateId: &certificateID,
			}},
		}},
	}}

	stateStore := NewStateStoreWithIngressClassParameters(ingressClassLister, ingressLister, serviceLister, parameters, nil)
	Expect(stateStore.BuildState(&ingressClassList.Items[0])).To(Succeed())
	Expect(stateStore.GetAllListenersForIngressClass()).To(Equal(sets.NewInt32(8080)))
	Expect(stateStore.IngressGroupState.ListenerTLSConfigMap).To(BeEmpty())
}

func TestBuildStateClassTCPDefaultKeepsIngressTLSFieldsIgnored(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()
	ingress := makeIngress("tcp-listener-default", map[string]string{
		util.IngressListenerTlsCertificateAnnotation: "ingress-certificate",
	}, "tcp-listener-default", 8080)
	ingress.Spec.Rules[0].Host = "tcp.example.com"
	ingress.Spec.TLS = []networkingv1.IngressTLS{{
		Hosts:      []string{"tcp.example.com"},
		SecretName: "ingress-secret",
	}}
	ingressList := &networkingv1.IngressList{Items: []networkingv1.Ingress{ingress}}
	services := util.GetServiceListResource("default", "tcp-listener-default", 8080)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, services)

	classCertificateID := "class-certificate"
	parameters := &v1beta1.IngressClassParameters{Spec: v1beta1.IngressClassParametersSpec{
		ListenerDefaults: &v1beta1.ListenerConfig{
			Protocol: util.ProtocolTCP,
			TLS:      &v1beta1.ListenerTLSConfig{CertificateId: &classCertificateID},
		},
	}}

	stateStore := NewStateStoreWithIngressClassParameters(ingressClassLister, ingressLister, serviceLister, parameters, nil)
	Expect(stateStore.BuildState(&ingressClassList.Items[0])).To(Succeed())
	Expect(stateStore.GetListenerProtocol(8080)).To(Equal(util.ProtocolTCP))
	artifact, artifactType := stateStore.GetTLSConfigForListener(8080)
	Expect(artifact).To(Equal(classCertificateID))
	Expect(artifactType).To(Equal(ArtifactTypeCertificate))
	Expect(stateStore.IngressGroupState.BackendSetTLSConfigMap).To(BeEmpty())
	backendSetName := util.GenerateBackendSetName("default", "tcp-listener-default", 8080)
	Expect(stateStore.GetListenerDefaultBackendSet(8080)).To(Equal(backendSetName))
}

func TestBuildStateTCPListenerTLSCanBeDisabledAndReenabledByPort(t *testing.T) {
	disabled := false
	enabled := true
	tests := []struct {
		name         string
		portEnabled  *bool
		wantArtifact string
	}{
		{
			name:         "global disable suppresses class and Ingress TLS",
			portEnabled:  nil,
			wantArtifact: "",
		},
		{
			name:         "port enable restores inherited class certificate",
			portEnabled:  &enabled,
			wantArtifact: "class-certificate",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			g := NewWithT(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			ingressClassList := util.GetIngressClassList()
			ingress := makeIngress("tcp-listener-enabled-default", map[string]string{
				util.IngressListenerTlsCertificateAnnotation: "ingress-certificate",
			}, "tcp-listener-enabled-default", 8080)
			ingress.Spec.Rules[0].Host = "tcp.example.com"
			ingress.Spec.TLS = []networkingv1.IngressTLS{{
				Hosts:      []string{"tcp.example.com"},
				SecretName: "ingress-secret",
			}}
			ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList,
				&networkingv1.IngressList{Items: []networkingv1.Ingress{ingress}},
				util.GetServiceListResource("default", "tcp-listener-enabled-default", 8080))

			classCertificateID := "class-certificate"
			parameters := &v1beta1.IngressClassParameters{Spec: v1beta1.IngressClassParametersSpec{
				ListenerDefaults: &v1beta1.ListenerConfig{
					Protocol: util.ProtocolTCP,
					TLS: &v1beta1.ListenerTLSConfig{
						Enabled:       &disabled,
						CertificateId: &classCertificateID,
					},
				},
				ListenerPortDefaults: []v1beta1.ListenerPortDefault{{
					Port: 8080,
					ListenerConfig: v1beta1.ListenerConfig{TLS: &v1beta1.ListenerTLSConfig{
						Enabled: test.portEnabled,
					}},
				}},
			}}

			stateStore := NewStateStoreWithIngressClassParameters(ingressClassLister, ingressLister, serviceLister, parameters, nil)
			g.Expect(stateStore.BuildState(&ingressClassList.Items[0])).To(Succeed())
			g.Expect(stateStore.GetListenerProtocol(8080)).To(Equal(util.ProtocolTCP))
			artifact, artifactType := stateStore.GetTLSConfigForListener(8080)
			g.Expect(artifact).To(Equal(test.wantArtifact))
			g.Expect(artifactType).To(Equal(ArtifactTypeCertificate))
			g.Expect(stateStore.IngressGroupState.BackendSetTLSConfigMap).To(BeEmpty())
		})
	}
}

func TestBuildStateRejectsDuplicateListenerPortDefaultsWithoutIngresses(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, &networkingv1.IngressList{}, &v1.ServiceList{})
	parameters := &v1beta1.IngressClassParameters{Spec: v1beta1.IngressClassParametersSpec{
		ListenerPortDefaults: []v1beta1.ListenerPortDefault{{Port: 443}, {Port: 443}},
	}}

	stateStore := NewStateStoreWithIngressClassParameters(ingressClassLister, ingressLister, serviceLister, parameters, nil)
	Expect(stateStore.BuildState(&ingressClassList.Items[0])).To(MatchError(
		"validation failure: duplicate listenerPortDefaults entry for port 443"))
}

func TestListenerWithSameSecrets(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(TlsConfigValidationsFilePath)

	secretName := "same_secret_name"
	ingressList.Items[0].Spec.TLS[0].SecretName = secretName
	ingressList.Items[1].Spec.TLS[0].SecretName = secretName

	testService := util.GetServiceListResource("default", "tls-test", 943)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).NotTo(HaveOccurred())
	bsName := util.GenerateBackendSetName("default", "tls-test", 943)
	artifact, artifactType := stateStore.GetTLSConfigForBackendSet(bsName)
	Expect(artifact).Should(Equal(secretName))
	Expect(artifactType).Should(Equal(ArtifactTypeSecret))

	artifact, artifactType = stateStore.GetTLSConfigForListener(943)
	Expect(artifact).Should(Equal(secretName))
	Expect(artifactType).Should(Equal(ArtifactTypeSecret))

	allBs := stateStore.GetAllBackendSetForIngressClass()
	Expect(len(allBs)).Should(Equal(2))
}

func TestListenerWithSecretAndCertificate(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(TlsConfigValidationsFilePath)

	ingressList.Items[1].Spec.TLS = []networkingv1.IngressTLS{}
	ingressList.Items[1].Annotations = map[string]string{util.IngressListenerTlsCertificateAnnotation: "certificateId"}

	testService := util.GetServiceListResource("default", "tls-test", 943)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	fmt.Printf("FATAL: %+v\n", err)
	Expect(err).NotTo(BeNil())
	Expect(err.Error()).Should(ContainSubstring(fmt.Sprintf(PortConflictMessage, 943)))
}

func TestListenerWithDifferentCertificates(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(TlsConfigValidationsFilePath)

	ingressList.Items[0].Spec.TLS = []networkingv1.IngressTLS{}
	ingressList.Items[0].Annotations = map[string]string{util.IngressListenerTlsCertificateAnnotation: "certificateId"}
	ingressList.Items[1].Spec.TLS = []networkingv1.IngressTLS{}
	ingressList.Items[1].Annotations = map[string]string{util.IngressListenerTlsCertificateAnnotation: "differentCertificateId"}

	testService := util.GetServiceListResource("default", "tls-test", 943)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).NotTo(BeNil())
	Expect(err.Error()).Should(ContainSubstring(fmt.Sprintf(PortConflictMessage, 943)))
}

func TestListenerWithSameCertificate(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(TlsConfigValidationsFilePath)

	certificateId := "certificateId"
	ingressList.Items[0].Spec.TLS = []networkingv1.IngressTLS{}
	ingressList.Items[0].Annotations = map[string]string{util.IngressListenerTlsCertificateAnnotation: certificateId}

	ingressList.Items[1].Spec.TLS = []networkingv1.IngressTLS{}
	ingressList.Items[1].Annotations = map[string]string{util.IngressListenerTlsCertificateAnnotation: certificateId}

	testService := util.GetServiceListResource("default", "tls-test", 943)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).NotTo(HaveOccurred())

	bsName := util.GenerateBackendSetName("default", "tls-test", 943)
	bsTlsConfig := stateStore.IngressGroupState.BackendSetTLSConfigMap[bsName]
	Expect(bsTlsConfig.Artifact).Should(Equal(certificateId))
	Expect(bsTlsConfig.Type).Should(Equal(ArtifactTypeCertificate))

	lstTlsConfig := stateStore.IngressGroupState.ListenerTLSConfigMap[943]
	Expect(lstTlsConfig.Artifact).Should(Equal(certificateId))
	Expect(lstTlsConfig.Type).Should(Equal(ArtifactTypeCertificate))
}

func TestIngressState(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(TestIngressStateFilePath)

	testService := util.GetServiceListResource("default", "tls-test", 943)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).NotTo(HaveOccurred())

	assertCases(stateStore)
}

func TestIngressStateWithPortName(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(TestIngressStateWithPortNameFilePath)

	testService := util.GetServiceListResourceWithPortName("default", "tls-test", 80, "tls-port")
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).NotTo(HaveOccurred())

	assertCases(stateStore)
}

func TestIngressStateWithNamedClasses(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(TestIngressStateWithNamedClassesFilePath)

	testService := util.GetServiceListResourceWithPortName("default", "tls-test", 80, "tls-port")
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).NotTo(HaveOccurred())

	assertCases(stateStore)
}

func assertCases(stateStore *StateStore) {
	ingressName := "ingress-state"
	allBs := stateStore.GetAllBackendSetForIngressClass()
	// 4 including default_ingress
	Expect(len(allBs)).Should(Equal(5))

	ingressBs := stateStore.GetIngressBackendSets(ingressName)
	Expect(len(ingressBs)).Should(Equal(3))

	ingressListeners := stateStore.GetIngressPorts(ingressName)
	Expect(len(ingressListeners)).Should(Equal(2))

	Expect(len(stateStore.IngressGroupState.BackendSetTLSConfigMap)).Should(Equal(3))
	Expect(len(stateStore.IngressGroupState.ListenerTLSConfigMap)).Should(Equal(3))

	artifact, artifactType := stateStore.GetTLSConfigForListener(80)
	Expect(artifact).Should(Equal("secret_name"))
	Expect(artifactType).Should(Equal(ArtifactTypeSecret))

	artifact, artifactType = stateStore.GetTLSConfigForListener(90)
	Expect(artifact).Should(Equal("secret_name"))
	Expect(artifactType).Should(Equal(ArtifactTypeSecret))

	artifact, artifactType = stateStore.GetTLSConfigForListener(100)
	Expect(artifact).Should(Equal(""))
	Expect(artifactType).Should(Equal(""))

	bsName := util.GenerateBackendSetName("default", "tls-test", 100)
	artifact, artifactType = stateStore.GetTLSConfigForBackendSet(bsName)
	Expect(artifact).Should(Equal(""))
	Expect(artifactType).Should(Equal(""))
}

func TestValidateHealthCheckerConfig(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(HealthCheckerConfigValidationsFilePath)

	testService := util.GetServiceListResource("default", "test-health-checker-annotation", 800)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).NotTo(HaveOccurred())

	defaultIngressHC := stateStore.GetBackendSetHealthChecker(util.DefaultBackendSetName)
	Expect(defaultIngressHC).Should(Equal(util.GetDefaultHeathChecker()))

	bsName := util.GenerateBackendSetName("default", "test-health-checker-annotation", 800)
	actualHc := stateStore.GetBackendSetHealthChecker(bsName)

	expectedHc := &loadbalancer.HealthCheckerDetails{
		Protocol:          common.String(util.ProtocolHTTP),
		UrlPath:           common.String("/health"),
		Port:              common.Int(8080),
		ReturnCode:        common.Int(200),
		Retries:           common.Int(3),
		TimeoutInMillis:   common.Int(3000),
		IntervalInMillis:  common.Int(10000),
		ResponseBodyRegex: common.String("*"),
		IsForcePlainText:  common.Bool(true),
	}

	Expect(actualHc).Should(Equal(expectedHc))
}

func TestValidateHealthCheckerConfigWithConflict(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(HealthCheckerConfigValidationsFilePath)

	ingressList.Items[1].Annotations[util.IngressHealthCheckPortAnnotation] = "9090"

	testService := util.GetServiceListResource("default", "test-health-checker-annotation", 800)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).Should(HaveOccurred())

	bsName := util.GenerateBackendSetName("default", "test-health-checker-annotation", 800)
	Expect(err.Error()).Should(ContainSubstring(fmt.Sprintf(HealthCheckerConflictMessage, bsName)))
}

func TestValidatePolicyConfig(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(BackendSetPolicyConfigValidationsFilePath)

	testService := util.GetServiceListResource("default", "test-policy-annotation", 900)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).NotTo(HaveOccurred())

	defaultIngressPolicy := stateStore.GetBackendSetPolicy(util.DefaultBackendSetName)
	Expect(defaultIngressPolicy).Should(Equal(util.DefaultBackendSetRoutingPolicy))

	bsName := util.GenerateBackendSetName("default", "test-policy-annotation", 900)
	actualPolicy := stateStore.GetBackendSetPolicy(bsName)
	Expect(actualPolicy).Should(Equal("ROUND_ROBIN"))
}

func TestValidatePolicyConfigWithConflict(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(BackendSetPolicyConfigValidationsFilePath)

	ingressList.Items[1].Annotations[util.IngressPolicyAnnotation] = "LEAST_CONNECTIONS"

	testService := util.GetServiceListResource("default", "test-policy-annotation", 900)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).Should(HaveOccurred())

	bsName := util.GenerateBackendSetName("default", "test-policy-annotation", 900)
	Expect(err.Error()).Should(ContainSubstring(fmt.Sprintf(PolicyConflictMessage, bsName)))
}

func TestValidateProtocolConfig(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(ListenerProtocolConfigValidationsFilePath)

	testService := util.GetServiceListResource("default", "test-protocol-annotation", 900)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).NotTo(HaveOccurred())

	actualProtocol := stateStore.GetListenerProtocol(900)
	Expect(actualProtocol).Should(Equal("HTTP2"))
}

func TestValidateProtocolConfigWithConflict(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(ListenerProtocolConfigValidationsFilePath)

	ingressList.Items[1].Annotations[util.IngressProtocolAnnotation] = "HTTP"

	testService := util.GetServiceListResource("default", "test-protocol-annotation", 900)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).Should(HaveOccurred())

	Expect(err.Error()).Should(ContainSubstring(fmt.Sprintf(ProtocolConflictMessage, 900)))
}

func TestSslTerminationAtLB(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(TestSslTerminationAtLb)

	certificateId := "certificateId"
	ingressList.Items[0].Spec.TLS = []networkingv1.IngressTLS{}
	ingressList.Items[0].Annotations = map[string]string{util.IngressListenerTlsCertificateAnnotation: certificateId}

	testService := util.GetServiceListResource("default", "tls-test", 443)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).NotTo(HaveOccurred())

	bsName := util.GenerateBackendSetName("default", "tls-test", 443)
	bsTlsConfig := stateStore.IngressGroupState.BackendSetTLSConfigMap[bsName]
	Expect(bsTlsConfig.Artifact).Should(Equal(""))
	Expect(bsTlsConfig.Type).Should(Equal(""))

	lstTlsConfig := stateStore.IngressGroupState.ListenerTLSConfigMap[443]
	Expect(lstTlsConfig.Artifact).Should(Equal(certificateId))
	Expect(lstTlsConfig.Type).Should(Equal(ArtifactTypeCertificate))
}

func TestValidateListenerDefaultBackendSet(t *testing.T) {
	RegisterTestingT(t)
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(DefaultBackendSetValidationsFilePath)

	testService := util.GetServiceListResource("default", "tcp-test", 8080)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).ShouldNot(HaveOccurred())

	bsName := util.GenerateBackendSetName("default", "host-es", 8080)
	Expect(stateStore.GetListenerDefaultBackendSet(8080)).Should(Equal(bsName))
}

func TestValidateListenerDefaultBackendSetWithConflict(t *testing.T) {
	RegisterTestingT(t)
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ingressClassList := util.GetIngressClassList()

	ingressList := util.ReadResourceAsIngressList(DefaultBackendSetValidationsFilePath)

	testService := util.GetServiceListResource("default", "tcp-test", 8080)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	ingressList.Items[1].Spec.Rules[0].HTTP.Paths[0].Backend.Service.Name = "tcp-test"

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).Should(HaveOccurred())

	Expect(err.Error()).Should(ContainSubstring(fmt.Sprintf(DefaultBackendSetConflictMessage, 8080)))
}

// Helper to build a minimal Ingress targeting a service/port with optional annotations
func makeIngress(name string, annotations map[string]string, svcName string, port int32) networkingv1.Ingress {
	pathType := networkingv1.PathType("Prefix")
	return networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:        name,
			Namespace:   "default",
			Annotations: annotations,
		},
		Spec: networkingv1.IngressSpec{
			Rules: []networkingv1.IngressRule{
				{
					IngressRuleValue: networkingv1.IngressRuleValue{
						HTTP: &networkingv1.HTTPIngressRuleValue{
							Paths: []networkingv1.HTTPIngressPath{
								{
									Path:     "/",
									PathType: &pathType,
									Backend: networkingv1.IngressBackend{
										Service: &networkingv1.IngressServiceBackend{
											Name: svcName,
											Port: networkingv1.ServiceBackendPort{Number: port},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func TestValidateSessionPersistence_NoConflict_LbCookie(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()

	// OCI SDK envelope: LB cookie
	ann := map[string]string{
		util.IngressLbCookieJSONAnnotation: `{}`,
	}
	ing := makeIngress("ing-lb-cookie", ann, "test-persist", 8080)
	ingressList := &networkingv1.IngressList{Items: []networkingv1.Ingress{ing}}

	testService := util.GetServiceListResource("default", "test-persist", 8080)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).NotTo(HaveOccurred())

	bsName := util.GenerateBackendSetName("default", "test-persist", 8080)
	app, lb := stateStore.GetBackendSetSessionPersistence(bsName)
	Expect(app).To(BeNil())
	Expect(lb).NotTo(BeNil())
}

func TestValidateSessionPersistence_NoConflict_AppCookie(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()

	// OCI SDK envelope: App cookie
	ann := map[string]string{
		util.IngressSessionPersistenceJSONAnnotation: `{"cookieName":"APPSESS"}`,
	}
	ing := makeIngress("ing-app-cookie", ann, "test-persist", 8081)
	ingressList := &networkingv1.IngressList{Items: []networkingv1.Ingress{ing}}

	testService := util.GetServiceListResource("default", "test-persist", 8081)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).NotTo(HaveOccurred())

	bsName := util.GenerateBackendSetName("default", "test-persist", 8081)
	app, lb := stateStore.GetBackendSetSessionPersistence(bsName)
	Expect(lb).To(BeNil())
	Expect(app).NotTo(BeNil())
	Expect(*app.CookieName).To(Equal("APPSESS"))
}

func TestValidateSessionPersistence_ReconcileOnConflict(t *testing.T) {
	RegisterTestingT(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ingressClassList := util.GetIngressClassList()

	// Two ingresses pointing to the same backend set but different persistence modes -> reconcile (prefer lbCookie)
	annLb := map[string]string{
		util.IngressLbCookieJSONAnnotation: `{}`,
	}
	annApp := map[string]string{
		util.IngressSessionPersistenceJSONAnnotation: `{"cookieName":"APPSESS"}`,
	}
	ing1 := makeIngress("ing-lb", annLb, "test-persist", 8082)
	ing2 := makeIngress("ing-app", annApp, "test-persist", 8082)
	ingressList := &networkingv1.IngressList{Items: []networkingv1.Ingress{ing1, ing2}}

	testService := util.GetServiceListResource("default", "test-persist", 8082)
	ingressClassLister, ingressLister, serviceLister := setUp(ctx, ingressClassList, ingressList, testService)

	stateStore := NewStateStore(ingressClassLister, ingressLister, serviceLister, nil)
	err := stateStore.BuildState(&ingressClassList.Items[0])
	Expect(err).NotTo(HaveOccurred())

	bsName := util.GenerateBackendSetName("default", "test-persist", 8082)
	app, lb := stateStore.GetBackendSetSessionPersistence(bsName)
	Expect(app).To(BeNil())
	Expect(lb).NotTo(BeNil())
}
