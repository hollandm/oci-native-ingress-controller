/*
 *
 * * OCI Native Ingress Controller
 *
 * * Copyright (c) 2023 Oracle America, Inc. and its affiliates.
 * * Licensed under the Universal Permissive License v 1.0 as shown at https://oss.oracle.com/licenses/upl/
 *
 */

package v1beta1

import (
	"encoding/json"
	"testing"
)

func TestIngressClassParametersDeepCopyListenerDefaults(t *testing.T) {
	certificateID := "certificate-a"
	portCertificateID := ""
	tlsEnabled := true
	portTLSEnabled := false
	clientAuthenticationEnabled := true
	portClientAuthenticationEnabled := false
	verifyDepth := int32(3)
	portVerifyDepth := int32(2)
	original := &IngressClassParameters{
		Spec: IngressClassParametersSpec{
			ListenerDefaults: &ListenerConfig{
				Protocol: "HTTP2",
				TLS: &ListenerTLSConfig{
					Enabled:       &tlsEnabled,
					CertificateId: &certificateID,
					ClientAuthentication: &ListenerClientAuthenticationConfig{
						Enabled:                        &clientAuthenticationEnabled,
						TrustedCertificateAuthorityIds: []string{"ca-a", "ca-b"},
						VerifyDepth:                    &verifyDepth,
					},
				},
			},
			ListenerPortDefaults: []ListenerPortDefault{{
				Port: 443,
				ListenerConfig: ListenerConfig{
					Protocol: "HTTP",
					TLS: &ListenerTLSConfig{
						Enabled:       &portTLSEnabled,
						CertificateId: &portCertificateID,
						ClientAuthentication: &ListenerClientAuthenticationConfig{
							Enabled:                        &portClientAuthenticationEnabled,
							TrustedCertificateAuthorityIds: []string{},
							VerifyDepth:                    &portVerifyDepth,
						},
					},
				},
			}},
		},
	}

	copy := original.DeepCopy()
	copy.Spec.ListenerDefaults.Protocol = "TCP"
	*copy.Spec.ListenerDefaults.TLS.Enabled = false
	*copy.Spec.ListenerDefaults.TLS.CertificateId = "certificate-b"
	*copy.Spec.ListenerDefaults.TLS.ClientAuthentication.Enabled = false
	copy.Spec.ListenerDefaults.TLS.ClientAuthentication.TrustedCertificateAuthorityIds[0] = "ca-c"
	*copy.Spec.ListenerDefaults.TLS.ClientAuthentication.VerifyDepth = 5
	copy.Spec.ListenerPortDefaults[0].Port = 8443
	*copy.Spec.ListenerPortDefaults[0].TLS.Enabled = true
	*copy.Spec.ListenerPortDefaults[0].TLS.CertificateId = "certificate-c"
	*copy.Spec.ListenerPortDefaults[0].TLS.ClientAuthentication.Enabled = true
	*copy.Spec.ListenerPortDefaults[0].TLS.ClientAuthentication.VerifyDepth = 4
	copy.Spec.ListenerPortDefaults[0].TLS.ClientAuthentication.TrustedCertificateAuthorityIds = append(
		copy.Spec.ListenerPortDefaults[0].TLS.ClientAuthentication.TrustedCertificateAuthorityIds, "ca-d")

	if original.Spec.ListenerDefaults.Protocol != "HTTP2" {
		t.Fatal("deep copy mutated global listener protocol")
	}
	if !*original.Spec.ListenerDefaults.TLS.Enabled {
		t.Fatal("deep copy mutated global TLS enabled flag")
	}
	if *original.Spec.ListenerDefaults.TLS.CertificateId != "certificate-a" {
		t.Fatal("deep copy mutated global certificate ID")
	}
	if !*original.Spec.ListenerDefaults.TLS.ClientAuthentication.Enabled {
		t.Fatal("deep copy mutated global client authentication enabled flag")
	}
	if original.Spec.ListenerDefaults.TLS.ClientAuthentication.TrustedCertificateAuthorityIds[0] != "ca-a" {
		t.Fatal("deep copy mutated global trusted CA IDs")
	}
	if *original.Spec.ListenerDefaults.TLS.ClientAuthentication.VerifyDepth != 3 {
		t.Fatal("deep copy mutated global verify depth")
	}
	if original.Spec.ListenerPortDefaults[0].Port != 443 {
		t.Fatal("deep copy mutated port default key")
	}
	if *original.Spec.ListenerPortDefaults[0].TLS.Enabled {
		t.Fatal("deep copy mutated explicit false port TLS enabled flag")
	}
	if *original.Spec.ListenerPortDefaults[0].TLS.CertificateId != "" {
		t.Fatal("deep copy mutated explicit empty port certificate ID")
	}
	if *original.Spec.ListenerPortDefaults[0].TLS.ClientAuthentication.Enabled {
		t.Fatal("deep copy mutated explicit false port client authentication flag")
	}
	if original.Spec.ListenerPortDefaults[0].TLS.ClientAuthentication.TrustedCertificateAuthorityIds == nil ||
		len(original.Spec.ListenerPortDefaults[0].TLS.ClientAuthentication.TrustedCertificateAuthorityIds) != 0 {
		t.Fatal("deep copy did not preserve explicit empty trusted CA list")
	}
	if *original.Spec.ListenerPortDefaults[0].TLS.ClientAuthentication.VerifyDepth != 2 {
		t.Fatal("deep copy mutated port verify depth")
	}
}

func TestIngressClassParametersListenerDefaultsJSONShape(t *testing.T) {
	tlsEnabled := false
	clientAuthenticationEnabled := false
	parameters := IngressClassParameters{Spec: IngressClassParametersSpec{
		ListenerDefaults: &ListenerConfig{Protocol: "HTTP"},
		ListenerPortDefaults: []ListenerPortDefault{{
			Port: 443,
			ListenerConfig: ListenerConfig{TLS: &ListenerTLSConfig{
				Enabled:              &tlsEnabled,
				ClientAuthentication: &ListenerClientAuthenticationConfig{Enabled: &clientAuthenticationEnabled},
			}},
		}},
	}}

	encoded, err := json.Marshal(parameters)
	if err != nil {
		t.Fatalf("marshal listener defaults: %v", err)
	}
	var object map[string]interface{}
	if err := json.Unmarshal(encoded, &object); err != nil {
		t.Fatalf("unmarshal listener defaults: %v", err)
	}
	spec := object["spec"].(map[string]interface{})
	if spec["listenerDefaults"].(map[string]interface{})["protocol"] != "HTTP" {
		t.Fatal("listenerDefaults did not use the expected JSON shape")
	}
	portDefault := spec["listenerPortDefaults"].([]interface{})[0].(map[string]interface{})
	if portDefault["port"] != float64(443) {
		t.Fatal("listenerPortDefaults did not encode its port key")
	}
	tls := portDefault["tls"].(map[string]interface{})
	if tls["enabled"] != false {
		t.Fatal("explicit false TLS setting was omitted")
	}
	clientAuthentication := tls["clientAuthentication"].(map[string]interface{})
	if clientAuthentication["enabled"] != false {
		t.Fatal("explicit false client authentication setting was omitted")
	}
}

func TestListenerTLSEnabledJSONTriState(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		wantEnabled *bool
	}{
		{name: "omitted", input: `{}`},
		{name: "null", input: `{"enabled":null}`},
		{name: "disabled", input: `{"enabled":false}`, wantEnabled: boolPointer(false)},
		{name: "enabled", input: `{"enabled":true}`, wantEnabled: boolPointer(true)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var config ListenerTLSConfig
			if err := json.Unmarshal([]byte(test.input), &config); err != nil {
				t.Fatalf("unmarshal listener TLS config: %v", err)
			}
			if test.wantEnabled == nil {
				if config.Enabled != nil {
					t.Fatalf("expected unspecified TLS enablement, got %v", *config.Enabled)
				}
				return
			}
			if config.Enabled == nil || *config.Enabled != *test.wantEnabled {
				t.Fatalf("expected TLS enabled %v, got %v", *test.wantEnabled, config.Enabled)
			}
		})
	}
}

func boolPointer(value bool) *bool {
	return &value
}
