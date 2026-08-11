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
	enabled := true
	portEnabled := false
	verifyDepth := int32(3)
	portVerifyDepth := int32(2)
	original := &IngressClassParameters{
		Spec: IngressClassParametersSpec{
			ListenerDefaults: &ListenerConfig{
				Protocol: "HTTP2",
				TLS: &ListenerTLSConfig{
					CertificateId: &certificateID,
					ClientAuthentication: &ListenerClientAuthenticationConfig{
						Enabled:                        &enabled,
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
						CertificateId: &portCertificateID,
						ClientAuthentication: &ListenerClientAuthenticationConfig{
							Enabled:                        &portEnabled,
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
	*copy.Spec.ListenerDefaults.TLS.CertificateId = "certificate-b"
	*copy.Spec.ListenerDefaults.TLS.ClientAuthentication.Enabled = false
	copy.Spec.ListenerDefaults.TLS.ClientAuthentication.TrustedCertificateAuthorityIds[0] = "ca-c"
	*copy.Spec.ListenerDefaults.TLS.ClientAuthentication.VerifyDepth = 5
	copy.Spec.ListenerPortDefaults[0].Port = 8443
	*copy.Spec.ListenerPortDefaults[0].TLS.CertificateId = "certificate-c"
	*copy.Spec.ListenerPortDefaults[0].TLS.ClientAuthentication.Enabled = true
	*copy.Spec.ListenerPortDefaults[0].TLS.ClientAuthentication.VerifyDepth = 4
	copy.Spec.ListenerPortDefaults[0].TLS.ClientAuthentication.TrustedCertificateAuthorityIds = append(
		copy.Spec.ListenerPortDefaults[0].TLS.ClientAuthentication.TrustedCertificateAuthorityIds, "ca-d")

	if original.Spec.ListenerDefaults.Protocol != "HTTP2" {
		t.Fatal("deep copy mutated global listener protocol")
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
	enabled := false
	parameters := IngressClassParameters{Spec: IngressClassParametersSpec{
		ListenerDefaults: &ListenerConfig{Protocol: "HTTP"},
		ListenerPortDefaults: []ListenerPortDefault{{
			Port: 443,
			ListenerConfig: ListenerConfig{TLS: &ListenerTLSConfig{
				ClientAuthentication: &ListenerClientAuthenticationConfig{Enabled: &enabled},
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
	clientAuthentication := portDefault["tls"].(map[string]interface{})["clientAuthentication"].(map[string]interface{})
	if clientAuthentication["enabled"] != false {
		t.Fatal("explicit false client authentication setting was omitted")
	}
}
