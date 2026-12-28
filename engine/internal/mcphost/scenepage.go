package mcphost

import (
	"fmt"
	"strconv"
	"strings"
)

// A scene longer than one tool result is read a page at a time. The built-in
// agent's results used to be cut at 24,000 runes instead: a numbered read of a
// 353-paragraph episode lost its last 40 paragraphs, asking again lost the same
// ones, and nothing told the model how to reach them.

const (
	// sceneResultMaxRunes is how long a whole linetta_read_scene result may be
	// before it is paged. It stays under the agent's 24,000-rune cap.
	sceneResultMaxRunes = 23000
	// minScenePageRunes is the least prose a page carries, however long the
	// summary that comes with it is.
	minScenePageRunes = 4000
	// scenePageFieldRunes is room for the paging fields themselves.
	scenePageFieldRunes = 200
)

// ScenePos is a place in a scene's text: a 1-based unit and how many runes of
// it come before. A unit is a paragraph in a numbered read and a line in any
// other, so positions from different kinds of read do not compare.
type ScenePos struct{ Unit, Offset int }

// String is the cursor that reads on from p.
func (p ScenePos) String() string {
	if p.Offset == 0 {
		return strconv.Itoa(p.Unit)
	}
	return fmt.Sprintf("%d:%d", p.Unit, p.Offset)
}

// Before reports whether p comes before q.
func (p ScenePos) Before(q ScenePos) bool {
	return p.Unit < q.Unit || (p.Unit == q.Unit && p.Offset < q.Offset)
}

// ParseSceneCursor reads a linetta_read_scene cursor: "314", or "314:6000" for
// the rest of a paragraph too long for one page.
func ParseSceneCursor(cursor string) (ScenePos, bool) {
	unit, offset, split := strings.Cut(strings.TrimSpace(cursor), ":")
	p := ScenePos{}
	var err error
	if p.Unit, err = strconv.Atoi(unit); err != nil || p.Unit < 1 {
		return ScenePos{}, false
	}
	if split {
		if p.Offset, err = strconv.Atoi(offset); err != nil || p.Offset < 0 {
			return ScenePos{}, false
		}
	}
	return p, true
}

// scenePage is the units a page carries, the first and last of them, and where
// the next page starts; next is nil on the last page.
type scenePage struct {
	units    []string
	from, to int
	next     *ScenePos
}

// pageScene takes whole units from start while their JSON fits in maxRunes.
// render gives a unit the form the text shows it in. A unit too long for a page
// of its own is split, so a page always carries something and none is lost.
// start must lie within units.
func pageScene(units []string, start ScenePos, maxRunes int, sep string, render func(n int, unit string) string) scenePage {
	page := scenePage{from: start.Unit, to: start.Unit}
	used, sepCost := 0, jsonRunes(sep)-2
	for n := start.Unit; n <= len(units); n++ {
		unit, skipped := []rune(units[n-1]), 0
		if n == start.Unit {
			skipped = start.Offset
			unit = unit[skipped:]
		}
		text := render(n, string(unit))
		cost := jsonRunes(text) - 2 + sepCost
		if used+cost <= maxRunes {
			page.units, page.to = append(page.units, text), n
			used += cost
			continue
		}
		if len(page.units) > 0 {
			page.next = &ScenePos{Unit: n}
			return page
		}
		keep, room := 0, maxRunes-(jsonRunes(render(n, ""))-2)
		for keep < len(unit) {
			if room -= jsonRunes(string(unit[keep])) - 2; room < 0 {
				break
			}
			keep++
		}
		keep = max(keep, 1)
		page.units = append(page.units, render(n, string(unit[:keep])))
		page.next = &ScenePos{Unit: n, Offset: skipped + keep}
		return page
	}
	return page
}
