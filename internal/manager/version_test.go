package manager

import "testing"

func TestParseVersion(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "v5.14.2", want: "v5.14.2"},
		{input: "5.14.2", want: "v5.14.2"},
		{input: "v1.2", want: "v1.2.0"},
		{input: "v1", want: "v1.0.0"},
		{input: "v1.2.3-beta.1", want: "v1.2.3-beta.1"},
		{input: "v1.2.3+build.7", want: "v1.2.3"},
	}
	for _, tt := range tests {
		got, err := ParseVersion(tt.input)
		if err != nil {
			t.Fatalf("ParseVersion(%q) error: %v", tt.input, err)
		}
		if got.String() != tt.want {
			t.Errorf("ParseVersion(%q).String() = %q, want %q", tt.input, got.String(), tt.want)
		}
	}
}

func TestParseVersionRejectsGarbage(t *testing.T) {
	for _, input := range []string{"", "latest", "v", "v1..2", "1.2.3.4"} {
		if _, err := ParseVersion(input); err == nil {
			t.Errorf("ParseVersion(%q) succeeded, want error", input)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{a: "v1.2.3", b: "v1.2.3", want: 0},
		{a: "v1.2.3", b: "1.2.3", want: 0},
		{a: "v1.2.3", b: "v1.10.0", want: -1},
		{a: "v1.10.0", b: "v1.2.3", want: 1},
		{a: "v1.2.3", b: "v1.2", want: 1},
		{a: "v1.2.3", b: "v1.2.3-beta.1", want: 1},
		{a: "v1.2.3-alpha", b: "v1.2.3-beta", want: -1},
		{a: "v1.2.3-alpha.2", b: "v1.2.3-alpha.10", want: -1},
		{a: "v1.2.3-1", b: "v1.2.3-alpha", want: -1},
		{a: "v1.2.3", b: "v1.2.3+build", want: 0},
	}
	for _, tt := range tests {
		got, err := CompareVersions(tt.a, tt.b)
		if err != nil {
			t.Fatalf("CompareVersions(%q, %q) error: %v", tt.a, tt.b, err)
		}
		if got != tt.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestExtractVersion(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "WebDAV-Service-Shell v1.2.3", want: "v1.2.3"},
		{input: "WebDAV version: 5.14.2", want: "5.14.2"},
		{input: "some prefix v2.0.1-beta.2 then text", want: "v2.0.1-beta.2"},
		{input: "no version here", want: ""},
	}
	for _, tt := range tests {
		got, err := ExtractVersion(tt.input)
		if tt.want == "" {
			if err == nil {
				t.Errorf("ExtractVersion(%q) = %q, want error", tt.input, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ExtractVersion(%q) error: %v", tt.input, err)
		}
		if got != tt.want {
			t.Errorf("ExtractVersion(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}
