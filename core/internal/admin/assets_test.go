// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package admin

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func get(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, string(body)
}

// The panel is reached inside a tailnet with no way out, so the page must
// load everything it needs from the admin server itself.
func TestPageLoadsNothingFromOtherHosts(t *testing.T) {
	s, err := New(Config{Store: newLinkServer(t).store})
	if err != nil {
		t.Fatal(err)
	}
	h := s.srv.Handler

	code, page := get(t, h, "/")
	if code != http.StatusOK {
		t.Fatalf("GET /: %d", code)
	}
	// The SVG namespace is an identifier, not a request.
	external := regexp.MustCompile(`(https?:)?//[a-zA-Z0-9.-]+\.[a-z]{2,}`)
	for _, m := range external.FindAllString(page, -1) {
		if m != "http://www.w3.org" {
			t.Errorf("page references another host: %s", m)
		}
	}

	// Stylesheet links, font urls and import-map entries alike.
	refs := regexp.MustCompile(`["'(](/assets/[^"')\s]+)`).FindAllStringSubmatch(page, -1)
	if len(refs) == 0 {
		t.Fatal("page references no local assets")
	}
	for _, ref := range refs {
		code, body := get(t, h, ref[1])
		if code != http.StatusOK || body == "" {
			t.Errorf("GET %s: %d", ref[1], code)
		}
		if strings.HasSuffix(ref[1], ".js") && !strings.Contains(body, "export") {
			t.Errorf("%s is not an ES module", ref[1])
		}
	}
}
