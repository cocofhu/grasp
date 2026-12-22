package blob

import "testing"

func FuzzBlobMediaType(f *testing.F) {
	f.Add("", []byte{})
	f.Add(" image/png; charset=binary ", []byte("\x89PNG\r\n\x1a\n"))
	f.Add("text/plain; charset=utf-8", []byte("plain text"))
	f.Add("image/webp", []byte("RIFF\x00\x00\x00\x00WEBP"))
	f.Fuzz(func(t *testing.T, contentType string, data []byte) {
		if len(contentType) > 4096 || len(data) > 4096 {
			t.Skip()
		}
		bare := StripContentTypeParams(contentType)
		if StripContentTypeParams(bare) != bare {
			t.Fatal("stripping content type parameters changed the result twice")
		}
		switch SniffSupportedImageMIME(data) {
		case "", "image/jpeg", "image/png", "image/gif", "image/webp":
		default:
			t.Fatal("image sniffing returned a type outside its supported set")
		}
	})
}
