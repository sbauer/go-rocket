package page

import (
	"bytes"
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/sbauer/go-rocket/rocketcast/internal/timeline"
)

func TestWrite(t *testing.T) {
	const name = `</script><script>alert("&'x")</script><!--` + "\u2028"
	match := &timeline.Timeline{
		Version: timeline.Version, Map: "Stadium_P", Players: []timeline.Player{{Name: name}}, Score: []timeline.Score{{}},
	}
	var page bytes.Buffer
	if err := Write(&page, "<b>"+name, match); err != nil {
		t.Fatal(err)
	}
	html := page.String()

	data := regexp.MustCompile(`(?s)<script id="timeline" type="application/json">(.*?)</script>`).FindStringSubmatch(html)
	if data == nil {
		t.Fatal("page has no timeline")
	}
	var got timeline.Timeline
	if err := json.Unmarshal([]byte(data[1]), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(&got, match) {
		t.Errorf("got timeline %+v, want %+v", &got, match)
	}

	if strings.Contains(html, "alert(\"") || strings.Contains(html, "<b>") {
		t.Error("a name is not escaped")
	}
	if got := strings.Count(html, "<script"); got != 5 || strings.Count(html, "</script>") != got {
		t.Errorf("got %d scripts, want 5", got)
	}
	for _, name := range []string{"style.css", "playback.js", "field.js", "renderer.js", "app.js"} {
		content, err := files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(html, string(content)) {
			t.Errorf("page does not contain %s unchanged", name)
		}
	}
	if match := regexp.MustCompile(`https?://|url\(|@import|\bsrc=`).FindString(html); match != "" {
		t.Errorf("page refers to another resource: %s", match)
	}
}
