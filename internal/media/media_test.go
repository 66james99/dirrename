package media

import "testing"

func TestNormalizeExtensions(t *testing.T) {
	got, err := NormalizeExtensions([]string{" .JPG ", "jpg", "MP4", ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "jpg" || got[1] != "mp4" {
		t.Fatalf("got %v", got)
	}

	if _, err := NormalizeExtensions([]string{"bad/ext"}); err == nil {
		t.Fatal("expected invalid extension error")
	}
	if _, err := NormalizeExtensions([]string{"", " "}); err == nil {
		t.Fatal("expected empty extension list error")
	}
}

func TestIsMedia(t *testing.T) {
	set := ExtensionSet([]string{"jpg", "mp4"})
	cases := map[string]bool{
		"A.JPG":        true,
		"b.mp4":        true,
		"c.jpeg":       false,
		"no-extension": false,
	}
	for name, want := range cases {
		if got := IsMedia(name, set); got != want {
			t.Errorf("IsMedia(%q) = %v, want %v", name, got, want)
		}
	}
}
