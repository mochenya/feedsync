package parser

import "testing"

func TestFormats(t *testing.T) {
	for _, doc := range []string{
		`<feed xmlns="http://www.w3.org/2005/Atom"><title>Blog</title><entry><id>a</id><title>Post</title><content type="text">Hello</content></entry></feed>`,
		`{"version":"https://jsonfeed.org/version/1","title":"Blog","items":[{"id":"a","title":"Post","content_text":"Hello"}]}`,
	} {
		d, err := Parse([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Entries) != 1 || d.Entries[0].Content != "Hello" || d.Entries[0].ExternalID != "guid:a" {
			t.Fatalf("%+v", d.Entries)
		}
	}
}
