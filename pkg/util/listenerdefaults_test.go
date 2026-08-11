/*
 *
 * * OCI Native Ingress Controller
 * *
 * * Copyright (c) 2023 Oracle America, Inc. and its affiliates.
 * * Licensed under the Universal Permissive License v 1.0 as shown at https://oss.oracle.com/upl/
 *
 */

package util

import (
	"testing"

	"github.com/oracle/oci-native-ingress-controller/api/v1beta1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestResolveListenerDefaultsOverlaysMatchingPortFieldByField(t *testing.T) {
	certificateID := " global-certificate "
	clearedCertificateID := ""
	globalDepth := int32(3)
	portDepth := int32(2)
	disabled := false
	parameters := &v1beta1.IngressClassParameters{Spec: v1beta1.IngressClassParametersSpec{
		ListenerDefaults: &v1beta1.ListenerConfig{
			Protocol: "http",
			TLS: &v1beta1.ListenerTLSConfig{
				CertificateId: &certificateID,
				ClientAuthentication: &v1beta1.ListenerClientAuthenticationConfig{
					TrustedCertificateAuthorityIds: []string{" ca-two ", "ca-one", "ca-two"},
					VerifyDepth:                    &globalDepth,
				},
			},
		},
		ListenerPortDefaults: []v1beta1.ListenerPortDefault{
			{
				Port: 443,
				ListenerConfig: v1beta1.ListenerConfig{
					Protocol: "http2",
					TLS: &v1beta1.ListenerTLSConfig{ClientAuthentication: &v1beta1.ListenerClientAuthenticationConfig{
						VerifyDepth: &portDepth,
					}},
				},
			},
			{
				Port: 8443,
				ListenerConfig: v1beta1.ListenerConfig{TLS: &v1beta1.ListenerTLSConfig{
					CertificateId: &clearedCertificateID,
					ClientAuthentication: &v1beta1.ListenerClientAuthenticationConfig{
						Enabled: &disabled,
					},
				}},
			},
		},
	}}

	resolved443 := ResolveListenerDefaults(parameters, 443)
	if resolved443.Protocol != ProtocolHTTP2 {
		t.Fatalf("protocol = %q, want %q", resolved443.Protocol, ProtocolHTTP2)
	}
	if resolved443.TLS == nil || resolved443.TLS.CertificateId == nil || *resolved443.TLS.CertificateId != "global-certificate" {
		t.Fatalf("global certificate was not inherited and normalized: %#v", resolved443.TLS)
	}
	clientAuthentication := resolved443.TLS.ClientAuthentication
	if clientAuthentication == nil || clientAuthentication.VerifyDepth == nil || *clientAuthentication.VerifyDepth != 2 {
		t.Fatalf("port verify depth did not override global depth: %#v", clientAuthentication)
	}
	if got := clientAuthentication.TrustedCertificateAuthorityIds; len(got) != 2 || got[0] != "ca-one" || got[1] != "ca-two" {
		t.Fatalf("trusted CA defaults were not inherited canonically: %#v", got)
	}

	resolved8443 := ResolveListenerDefaults(parameters, 8443)
	if resolved8443.TLS == nil || resolved8443.TLS.CertificateId == nil || *resolved8443.TLS.CertificateId != "" {
		t.Fatalf("explicit empty certificate did not clear the global default: %#v", resolved8443.TLS)
	}
	if resolved8443.TLS.ClientAuthentication == nil || resolved8443.TLS.ClientAuthentication.Enabled == nil ||
		*resolved8443.TLS.ClientAuthentication.Enabled {
		t.Fatalf("explicit false did not disable inherited client authentication: %#v", resolved8443.TLS.ClientAuthentication)
	}

	resolved80 := ResolveListenerDefaults(parameters, 80)
	if resolved80.Protocol != ProtocolHTTP || resolved80.TLS == nil || resolved80.TLS.CertificateId == nil ||
		*resolved80.TLS.CertificateId != "global-certificate" {
		t.Fatalf("non-matching port did not retain global defaults: %#v", resolved80)
	}

	if certificateID != " global-certificate " || globalDepth != 3 {
		t.Fatal("resolving defaults mutated the source configuration")
	}
}

func TestResolveListenerDefaultsReplacesAndClearsTrustedCALists(t *testing.T) {
	disabled := false
	parameters := &v1beta1.IngressClassParameters{Spec: v1beta1.IngressClassParametersSpec{
		ListenerDefaults: &v1beta1.ListenerConfig{TLS: &v1beta1.ListenerTLSConfig{
			ClientAuthentication: &v1beta1.ListenerClientAuthenticationConfig{
				TrustedCertificateAuthorityIds: []string{"global-ca-one", "global-ca-two"},
			},
		}},
		ListenerPortDefaults: []v1beta1.ListenerPortDefault{
			{
				Port: 443,
				ListenerConfig: v1beta1.ListenerConfig{TLS: &v1beta1.ListenerTLSConfig{
					ClientAuthentication: &v1beta1.ListenerClientAuthenticationConfig{
						TrustedCertificateAuthorityIds: []string{" port-ca ", "port-ca"},
					},
				}},
			},
			{
				Port: 8443,
				ListenerConfig: v1beta1.ListenerConfig{TLS: &v1beta1.ListenerTLSConfig{
					ClientAuthentication: &v1beta1.ListenerClientAuthenticationConfig{
						Enabled:                        &disabled,
						TrustedCertificateAuthorityIds: []string{},
					},
				}},
			},
		},
	}}

	tests := []struct {
		name        string
		port        int32
		wantCAIDs   []string
		wantEnabled *bool
	}{
		{name: "port list replaces global list", port: 443, wantCAIDs: []string{"port-ca"}},
		{name: "empty port list clears global list", port: 8443, wantCAIDs: nil, wantEnabled: &disabled},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resolved := ResolveListenerDefaults(parameters, test.port)
			clientAuthentication := resolved.TLS.ClientAuthentication
			if got := clientAuthentication.TrustedCertificateAuthorityIds; !equalStrings(got, test.wantCAIDs) {
				t.Fatalf("trusted CA IDs = %#v, want %#v", got, test.wantCAIDs)
			}
			if test.wantEnabled != nil && (clientAuthentication.Enabled == nil ||
				*clientAuthentication.Enabled != *test.wantEnabled) {
				t.Fatalf("enabled = %#v, want %t", clientAuthentication.Enabled, *test.wantEnabled)
			}
		})
	}
}

func TestResolveListenerDefaultsTLSDisableAndReenable(t *testing.T) {
	disabled := false
	enabled := true
	certificateID := "global-certificate"
	parameters := &v1beta1.IngressClassParameters{Spec: v1beta1.IngressClassParametersSpec{
		ListenerDefaults: &v1beta1.ListenerConfig{TLS: &v1beta1.ListenerTLSConfig{
			Enabled:       &disabled,
			CertificateId: &certificateID,
		}},
		ListenerPortDefaults: []v1beta1.ListenerPortDefault{
			{
				Port: 443,
				ListenerConfig: v1beta1.ListenerConfig{TLS: &v1beta1.ListenerTLSConfig{
					Enabled: &enabled,
				}},
			},
			{
				Port:           8443,
				ListenerConfig: v1beta1.ListenerConfig{TLS: &v1beta1.ListenerTLSConfig{}},
			},
		},
	}}

	resolved443 := ResolveListenerDefaults(parameters, 443)
	if resolved443.TLS == nil || resolved443.TLS.Enabled == nil || !*resolved443.TLS.Enabled {
		t.Fatalf("port override did not re-enable inherited TLS: %#v", resolved443.TLS)
	}
	if resolved443.TLS.CertificateId == nil || *resolved443.TLS.CertificateId != certificateID {
		t.Fatalf("re-enabled TLS did not retain inherited certificate: %#v", resolved443.TLS)
	}

	resolved8443 := ResolveListenerDefaults(parameters, 8443)
	if resolved8443.TLS == nil || resolved8443.TLS.Enabled == nil || *resolved8443.TLS.Enabled {
		t.Fatalf("omitted port enabled value did not inherit the global disable: %#v", resolved8443.TLS)
	}
	if resolved8443.TLS.CertificateId == nil || *resolved8443.TLS.CertificateId != certificateID {
		t.Fatalf("disabled TLS did not preserve dormant inherited fields: %#v", resolved8443.TLS)
	}

	resolved80 := ResolveListenerDefaults(parameters, 80)
	if resolved80.TLS == nil || resolved80.TLS.Enabled == nil || *resolved80.TLS.Enabled {
		t.Fatalf("global TLS disable was not retained: %#v", resolved80.TLS)
	}
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func TestDetermineListenerProtocolUsesIngressThenClassThenControllerDefault(t *testing.T) {
	config := v1beta1.ListenerConfig{Protocol: "tcp"}
	if got := DetermineListenerProtocol(nil, config); got != ProtocolTCP {
		t.Fatalf("class protocol = %q, want %q", got, ProtocolTCP)
	}

	ingress := &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{
		IngressProtocolAnnotation: "http2",
	}}}
	if got := DetermineListenerProtocol(ingress, config); got != ProtocolHTTP2 {
		t.Fatalf("Ingress protocol = %q, want %q", got, ProtocolHTTP2)
	}

	if got := DetermineListenerProtocol(&networkingv1.Ingress{}, v1beta1.ListenerConfig{}); got != ProtocolHTTP {
		t.Fatalf("controller default protocol = %q, want %q", got, ProtocolHTTP)
	}
}

func TestValidateListenerDefaultsRejectsDuplicatePorts(t *testing.T) {
	parameters := &v1beta1.IngressClassParameters{Spec: v1beta1.IngressClassParametersSpec{
		ListenerPortDefaults: []v1beta1.ListenerPortDefault{{Port: 443}, {Port: 443}},
	}}
	if err := ValidateListenerDefaults(parameters); err == nil || err.Error() != "duplicate listenerPortDefaults entry for port 443" {
		t.Fatalf("ValidateListenerDefaults() error = %v", err)
	}
}

func TestGetListenerMtlsDefaultSupportsInheritanceAndExplicitDisable(t *testing.T) {
	verifyDepth := int32(2)
	config := v1beta1.ListenerConfig{TLS: &v1beta1.ListenerTLSConfig{
		ClientAuthentication: &v1beta1.ListenerClientAuthenticationConfig{
			TrustedCertificateAuthorityIds: []string{"ca-two", " ca-one ", "ca-two"},
			VerifyDepth:                    &verifyDepth,
		},
	}}

	resolved, err := GetListenerMtlsDefault(config)
	if err != nil {
		t.Fatalf("GetListenerMtlsDefault returned an error: %v", err)
	}
	if resolved == nil || !resolved.Enabled || resolved.VerifyDepth != 2 || len(resolved.TrustedCertificateAuthorityIds) != 2 ||
		resolved.TrustedCertificateAuthorityIds[0] != "ca-one" || resolved.TrustedCertificateAuthorityIds[1] != "ca-two" {
		t.Fatalf("unexpected normalized mTLS defaults: %#v", resolved)
	}

	disabled := false
	config.TLS.ClientAuthentication.Enabled = &disabled
	resolved, err = GetListenerMtlsDefault(config)
	if err != nil || resolved == nil || resolved.Enabled || len(resolved.TrustedCertificateAuthorityIds) != 0 {
		t.Fatalf("explicit disable was not preserved: config=%#v err=%v", resolved, err)
	}

	enabled := true
	config.TLS.ClientAuthentication = &v1beta1.ListenerClientAuthenticationConfig{Enabled: &enabled}
	if _, err = GetListenerMtlsDefault(config); err == nil {
		t.Fatal("enabled client authentication without trusted CAs should fail")
	}
}
