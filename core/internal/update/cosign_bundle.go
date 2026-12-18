// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package update

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"

	"github.com/sigstore/sigstore-go/pkg/bundle"
)

// legacyBundle is the bundle `cosign sign-blob --bundle` writes without
// --new-bundle-format: the signature, the PEM signing certificate, and the
// Rekor entry with its signed entry timestamp.
type legacyBundle struct {
	Base64Signature string `json:"base64Signature"`
	Cert            string `json:"cert"` // base64 of the PEM certificate
	RekorBundle     struct {
		SignedEntryTimestamp string `json:"SignedEntryTimestamp"`
		Payload              struct {
			Body           string `json:"body"` // base64 of the canonical entry
			IntegratedTime int64  `json:"integratedTime"`
			LogIndex       int64  `json:"logIndex"`
			LogID          string `json:"logID"` // hex
		} `json:"Payload"`
	} `json:"rekorBundle"`
}

// parseBundle reads a Sigstore bundle for blob: the protobuf bundle, or a
// legacy cosign bundle, which it restates as the v0.1 protobuf bundle that
// carries the same certificate, signature and Rekor promise.
func parseBundle(raw, blob []byte) (*bundle.Bundle, error) {
	var probe struct {
		MediaType string `json:"mediaType"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, err
	}
	if probe.MediaType == "" {
		var err error
		if raw, err = fromLegacy(raw, blob); err != nil {
			return nil, fmt.Errorf("legacy cosign bundle: %w", err)
		}
	}
	var b bundle.Bundle
	if err := b.UnmarshalJSON(raw); err != nil {
		return nil, err
	}
	return &b, nil
}

// fromLegacy restates a legacy cosign bundle as v0.1 protobuf bundle JSON.
// The message digest is blob's: a blob the entry was not made for fails
// verification against the entry's recorded hash.
func fromLegacy(raw, blob []byte) ([]byte, error) {
	var l legacyBundle
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil, err
	}
	p := l.RekorBundle.Payload
	if l.Base64Signature == "" || l.Cert == "" || p.Body == "" || l.RekorBundle.SignedEntryTimestamp == "" {
		return nil, errors.New("signature, certificate or Rekor entry missing")
	}
	certPEM, err := base64.StdEncoding.DecodeString(l.Cert)
	if err != nil {
		return nil, fmt.Errorf("certificate: %w", err)
	}
	block, _ := pem.Decode(certPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("certificate: not a PEM certificate")
	}
	logID, err := hex.DecodeString(p.LogID)
	if err != nil {
		return nil, fmt.Errorf("log ID: %w", err)
	}
	digest := sha256.Sum256(blob)
	b64 := base64.StdEncoding.EncodeToString
	return json.Marshal(map[string]any{
		"mediaType": "application/vnd.dev.sigstore.bundle+json;version=0.1",
		"verificationMaterial": map[string]any{
			"x509CertificateChain": map[string]any{
				"certificates": []any{map[string]any{"rawBytes": b64(block.Bytes)}},
			},
			"tlogEntries": []any{map[string]any{
				"logIndex":          fmt.Sprint(p.LogIndex),
				"logId":             map[string]any{"keyId": b64(logID)},
				"kindVersion":       map[string]any{"kind": "hashedrekord", "version": "0.0.1"},
				"integratedTime":    fmt.Sprint(p.IntegratedTime),
				"inclusionPromise":  map[string]any{"signedEntryTimestamp": l.RekorBundle.SignedEntryTimestamp},
				"canonicalizedBody": p.Body,
			}},
		},
		"messageSignature": map[string]any{
			"messageDigest": map[string]any{"algorithm": "SHA2_256", "digest": b64(digest[:])},
			"signature":     l.Base64Signature,
		},
	})
}
