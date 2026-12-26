package document

import "testing"

func TestImageMimeTrustsOnlyTheFirstBytes(t *testing.T) {
	for name, tc := range map[string]struct {
		data []byte
		want string
	}{
		"a PNG":                   {[]byte("\x89PNG\r\n\x1a\nrest"), "image/png"},
		"a JPEG":                  {[]byte("\xff\xd8\xff\xe0rest"), "image/jpeg"},
		"a truncated PNG":         {[]byte("\x89PNG"), ""},
		"nothing":                 {nil, ""},
		"a GIF":                   {[]byte("GIF89a"), ""},
		"an SVG":                  {[]byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), ""},
		"text after the PNG name": {[]byte("PNG\x89\r\n\x1a\n"), ""},
	} {
		if got := ImageMime(tc.data); got != tc.want {
			t.Errorf("%s: ImageMime = %q, want %q", name, got, tc.want)
		}
	}
}
