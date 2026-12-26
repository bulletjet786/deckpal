package sites

import "testing"

func TestDefaultSites(t *testing.T) {
	list := DefaultSites()
	if len(list) == 0 {
		t.Fatal("expected at least one default site")
	}

	foundBilibili := false
	for _, s := range list {
		if s.Name == "" || s.URL == "" {
			t.Errorf("site %+v has empty Name or URL", s)
		}
		if _, err := ValidateURL(s.URL); err != nil {
			t.Errorf("site %q has invalid URL %q: %v", s.Name, s.URL, err)
		}
		if s.ID == "bilibili" && s.HostDisplay() == "www.bilibili.com" {
			foundBilibili = true
		}
	}
	if !foundBilibili {
		t.Fatal("expected built-in bilibili site in DefaultSites()")
	}
}

func TestValidateURL(t *testing.T) {
	valid := []string{
		"https://www.bilibili.com",
		"http://127.0.0.1:9090/ui/",
		"  https://steamdb.info/  ",
	}
	for _, raw := range valid {
		if _, err := ValidateURL(raw); err != nil {
			t.Errorf("expected %q to be valid, got error: %v", raw, err)
		}
	}

	invalid := []string{
		"",
		"   ",
		"javascript:alert(1)",
		"file:///etc/passwd",
		"https://",
		"bilibili.com",
	}
	for _, raw := range invalid {
		if _, err := ValidateURL(raw); err == nil {
			t.Errorf("expected %q to fail validation, but succeeded", raw)
		}
	}
}
