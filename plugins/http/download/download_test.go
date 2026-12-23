package download

import "testing"

func TestSanitizeDownloadFilename(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"", ""},
		{"  ", ""},
		{"  Report 10_\u5de5\u7a0b-Az  ", "Report 10_\u5de5\u7a0b-Az"},
		{"path/to\\file.json", "path_to_file_json"},
		{"a\r\n\"b\x00", "a___b_"},
	} {
		if got := SanitizeDownloadFilename(tc.input); got != tc.want {
			t.Errorf("SanitizeDownloadFilename(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}
