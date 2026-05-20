package agent

import (
	"context"
	"strings"
	"testing"
)

func TestExtractCommandKeywords(t *testing.T) {
	query := "get the docker system df in mb and without colors and tar extract"
	expected := []string{"docker", "system", "df", "tar", "extract"}
	
	candidates := extractCommandKeywords(query)
	
	// Create a map for quick lookup
	candMap := make(map[string]bool)
	for _, c := range candidates {
		candMap[c] = true
	}
	
	for _, exp := range expected {
		if !candMap[exp] {
			t.Errorf("expected candidate %q was not extracted", exp)
		}
	}
	
	// Ensure stop words are NOT in the list
	stopWords := []string{"get", "the", "in", "and", "without", "my"}
	for _, sw := range stopWords {
		if candMap[sw] {
			t.Errorf("stop word %q was erroneously extracted", sw)
		}
	}
}

func TestStripManFormatting(t *testing.T) {
	// Simulated backspaced formatting
	// e.g. "l\bls\bs" for bold "ls" and "_\bl" for underlined "l"
	input := "l\bls\bs and _\bl"
	expected := "ls and l"
	
	cleaned := stripManFormatting(input)
	if cleaned != expected {
		t.Errorf("expected %q, got %q", expected, cleaned)
	}
}

func TestFetchLocalManPage(t *testing.T) {
	ctx := context.Background()
	// Test on standard command 'man' itself, which is guaranteed to be on any system
	content := fetchLocalManPage(ctx, "man")
	
	if content == "" {
		// Try 'ls' if 'man' didn't work for some reason
		content = fetchLocalManPage(ctx, "ls")
	}
	
	if content == "" {
		t.Skip("local man pages are not accessible or installed in this environment")
	}
	
	// Verify that it contains common man sections like NAME or SYNOPSIS or DESCRIPTION
	lowerContent := strings.ToLower(content)
	hasKeywords := strings.Contains(lowerContent, "name") || strings.Contains(lowerContent, "synopsis") || strings.Contains(lowerContent, "description") || strings.Contains(lowerContent, "manual")
	if !hasKeywords {
		t.Errorf("fetched man page did not contain standard man page keywords: %s", content)
	}
}
