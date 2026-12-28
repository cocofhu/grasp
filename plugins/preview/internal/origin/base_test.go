package origin

import "testing"

func TestValidatePlatformOrigin(t *testing.T) {
	base, _ := ParseBase("https://grasp-preview.other-site.com")
	if warn, err := base.ValidatePlatformOrigin("https://grasp.example.com", true); err != nil || warn != "" {
		t.Fatalf("valid prod cross-site failed: warn=%q err=%v", warn, err)
	}

	sameSite, _ := ParseBase("https://preview.example.com")
	if _, err := sameSite.ValidatePlatformOrigin("https://grasp.example.com", true); err == nil {
		t.Fatal("expected production same-site error")
	}
	if warn, err := sameSite.ValidatePlatformOrigin("https://grasp.example.com", false); err != nil || warn == "" {
		t.Fatalf("expected non-prod same-site warning, got warn=%q err=%v", warn, err)
	}

	httpBase, _ := ParseBase("http://grasp-preview.other-site.com")
	if _, err := httpBase.ValidatePlatformOrigin("https://grasp.example.com", true); err == nil {
		t.Fatal("expected production non-https error")
	}

	localhostBase, _ := ParseBase("https://preview.localhost")
	if _, err := localhostBase.ValidatePlatformOrigin("https://grasp.example.com", true); err == nil {
		t.Fatal("expected production localhost error")
	}

	nested, _ := ParseBase("https://sub.grasp.example.com")
	if _, err := nested.ValidatePlatformOrigin("https://grasp.example.com", false); err == nil {
		t.Fatal("expected nested subdomain of platform to fail")
	}
	if _, err := base.ValidatePlatformOrigin("https://grasp-preview.other-site.com", false); err == nil {
		t.Fatal("expected identical host to fail")
	}

	// A Unicode platform host and a Punycode preview base on the same
	// registrable site must still be recognized as the same site.
	idnBase, err := ParseBase("https://preview.xn--fsqu00a.com")
	if err != nil {
		t.Fatalf("ParseBase punycode: %v", err)
	}
	if _, err := idnBase.ValidatePlatformOrigin("https://grasp.例子.com", true); err == nil {
		t.Fatal("expected production same-site error for Unicode/Punycode spellings of one site")
	}
	if warn, err := idnBase.ValidatePlatformOrigin("https://grasp.例子.com", false); err != nil || warn == "" {
		t.Fatalf("expected non-prod same-site warning for IDN site, got warn=%q err=%v", warn, err)
	}
	idnNested, _ := ParseBase("https://preview.xn--fsqu00a.com")
	if _, err := idnNested.ValidatePlatformOrigin("https://例子.com", false); err == nil {
		t.Fatal("expected preview base nested under Unicode platform host to fail")
	}
	// IDNA mapping must run before lowercasing: Go maps U+0130 "İ" to a plain
	// "i", while UTS #46 keeps the dot (xn--istanbul-o0e), a different site.
	dottedBase, err := ParseBase("https://preview.xn--istanbul-o0e.com")
	if err != nil {
		t.Fatalf("ParseBase dotted-I punycode: %v", err)
	}
	if _, err := dottedBase.ValidatePlatformOrigin("https://grasp.İstanbul.com", true); err == nil {
		t.Fatal("expected production same-site error for İstanbul.com vs xn--istanbul-o0e.com")
	}
	plainBase, _ := ParseBase("https://preview.istanbul.com")
	if _, err := plainBase.ValidatePlatformOrigin("https://grasp.İstanbul.com", true); err != nil {
		t.Fatalf("istanbul.com and İstanbul.com are different sites, got %v", err)
	}
	if got, err := asciiHost("GRASP.Example.COM."); err != nil || got != "grasp.example.com" {
		t.Fatalf("asciiHost ASCII = %q, %v", got, err)
	}
	// Pure-ASCII hosts the IDNA profile rejects (container names) still work.
	if _, err := base.ValidatePlatformOrigin("http://grasp_server:8080", false); err != nil {
		t.Fatalf("underscore platform host rejected: %v", err)
	}
}
