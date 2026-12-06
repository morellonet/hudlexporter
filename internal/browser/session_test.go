package browser

import "testing"

func TestURLAuthClassification(t *testing.T) {
	loginURLs := []string{
		"https://identity.hudl.com/u/login?state=abc",
		"https://www.hudl.com/login",
		"https://www.hudl.com/login?forward=%2Flibrary",
		"https://hudl.auth0.com/authorize",
	}
	for _, u := range loginURLs {
		if !IsLoginURL(u) {
			t.Errorf("IsLoginURL(%q) = false, want true", u)
		}
		if IsAuthenticatedHudlURL(u) {
			t.Errorf("IsAuthenticatedHudlURL(%q) = true, want false", u)
		}
	}

	authedURLs := []string{
		"https://www.hudl.com/home",
		"https://www.hudl.com/library/12345",
		"https://www.hudl.com/video/3/123/456",
		"https://app.hudl.com/team/v3/999/watch/abc",
	}
	for _, u := range authedURLs {
		if IsLoginURL(u) {
			t.Errorf("IsLoginURL(%q) = true, want false", u)
		}
		if !IsAuthenticatedHudlURL(u) {
			t.Errorf("IsAuthenticatedHudlURL(%q) = false, want true", u)
		}
	}

	// Marketing root should NOT count as authenticated
	if IsAuthenticatedHudlURL("https://www.hudl.com/") {
		t.Errorf("marketing root should not be treated as authenticated")
	}
}
