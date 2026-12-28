package desktop

import (
	"strings"
	"testing"
)

func TestTesseractALTO(t *testing.T) {
	const data = `<alto xmlns="http://www.loc.gov/standards/alto/ns-v3#"><Layout><Page><TextLine><String HPOS="12" VPOS="31" WIDTH="42" HEIGHT="18" CONTENT="文&amp;字" WC="0.97"/><String HPOS="60" VPOS="31" WIDTH="18" HEIGHT="18" CONTENT="OK" WC="1.0"/></TextLine></Page></Layout></alto>`
	words, truncated, err := readALTO(strings.NewReader(data), 1)
	if err != nil || !truncated || len(words) != 1 || words[0].Text != "文&字" || words[0].Bounds.Center() != (Point{X: 33, Y: 40}) || words[0].Confidence != .97 {
		t.Fatal(words, truncated, err)
	}
	words, truncated, err = readALTO(strings.NewReader(data), 2)
	if err != nil || truncated || len(words) != 2 {
		t.Fatal(words, truncated, err)
	}
	for _, bad := range []string{"", "<alto>", "<invalid/>", `<alto><String CONTENT="x"/></alto>`} {
		if _, _, err = readALTO(strings.NewReader(bad), 1); err == nil {
			t.Fatal("accepted malformed ALTO", bad)
		}
	}
}
