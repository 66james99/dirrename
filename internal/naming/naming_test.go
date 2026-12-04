package naming

import (
	"testing"
	"time"
)

func mustParse(t *testing.T, raw string) *Pattern {
	t.Helper()
	p, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse(%q): %v", raw, err)
	}
	return p
}

func date(year int, month time.Month, day, hour int) time.Time {
	return time.Date(year, month, day, hour, 0, 0, 0, time.UTC)
}

func TestParseRejectsUnknownAndUnterminated(t *testing.T) {
	if _, err := Parse("%nope%"); err == nil {
		t.Fatal("expected unknown token error")
	}
	if _, err := Parse("100%"); err == nil {
		t.Fatal("expected unterminated token error")
	}
	if _, err := Parse("100%% done"); err != nil {
		t.Fatalf("literal percent: %v", err)
	}
}

func TestRenderEarliest(t *testing.T) {
	p := mustParse(t, "%date% - %originalname%")
	times := []time.Time{
		date(2022, time.December, 31, 9),
		date(2023, time.March, 7, 12),
	}
	res := p.Render(Data{OriginalName: "Trip", Times: times, Count: 2}, ModeEarliest)
	if res.Name != "2022-12-31 - Trip" {
		t.Fatalf("name = %q", res.Name)
	}
	if res.Spans {
		t.Fatal("earliest mode should not report spans")
	}
	if res.MissingDate {
		t.Fatal("unexpected missing date")
	}
}

func TestRenderRangeAcrossMonthsAndYears(t *testing.T) {
	p := mustParse(t, "%monthofyear%")
	times := []time.Time{
		date(2023, time.March, 7, 12),
		date(2023, time.July, 2, 12),
	}
	res := p.Render(Data{Times: times}, ModeRange)
	if res.Name != "03-07" || !res.Spans {
		t.Fatalf("got name=%q spans=%v", res.Name, res.Spans)
	}

	times = append(times, date(2024, time.February, 1, 12))
	res = p.Render(Data{Times: times}, ModeRange)
	if res.Name != "2023-03 - 2024-02" {
		t.Fatalf("got %q", res.Name)
	}
}

func TestRenderMissingDate(t *testing.T) {
	p := mustParse(t, "%year%")
	res := p.Render(Data{OriginalName: "x"}, ModeEarliest)
	if !res.MissingDate {
		t.Fatal("expected missing date")
	}
}

func TestRenderNonDateTokens(t *testing.T) {
	p := mustParse(t, "%originalname% (%count%)")
	res := p.Render(Data{OriginalName: "Rome", Count: 12}, ModeRange)
	if res.MissingDate {
		t.Fatal("non-date tokens must not require dates")
	}
	if res.Name != "Rome (12)" {
		t.Fatalf("got %q", res.Name)
	}
}

func TestPatternShape(t *testing.T) {
	p := mustParse(t, "%date% - %originalname%")
	re, err := p.ShapeRegexp()
	if err != nil {
		t.Fatal(err)
	}
	if !re.MatchString("2023-03-07 - Anything") {
		t.Fatal("expected shape to match")
	}
	if re.MatchString("2023-03-07") {
		t.Fatal("shape must require the whole pattern")
	}

	plain := mustParse(t, "%originalname%")
	if plain.HasStructuredTokens() {
		t.Fatal("only-original pattern must not be structured")
	}
	if !p.HasStructuredTokens() {
		t.Fatal("date pattern must be structured")
	}
}

func TestStripPrefix(t *testing.T) {
	got, matched, err := StripPrefix("2020-03-07 Trip", `\d{4}-\d{2}-\d{2}\s+`)
	if err != nil {
		t.Fatal(err)
	}
	if !matched || got != "Trip" {
		t.Fatalf("got %q matched=%v", got, matched)
	}

	got, matched, err = StripPrefix("Trip", `\d{4}`)
	if err != nil {
		t.Fatal(err)
	}
	if matched || got != "Trip" {
		t.Fatalf("unexpected strip: %q %v", got, matched)
	}

	if _, _, err := StripPrefix("x", "("); err == nil {
		t.Fatal("expected regexp error")
	}
}

func TestValidateName(t *testing.T) {
	bad := []string{"", ".", "..", "a/b", "a\\b", string([]byte{0x1f})}
	for _, name := range bad {
		if err := ValidateName(name); err == nil {
			t.Errorf("ValidateName(%q) = nil, want error", name)
		}
	}
	if err := ValidateName("2023-03-07 - Trip"); err != nil {
		t.Fatalf("valid name rejected: %v", err)
	}
}
