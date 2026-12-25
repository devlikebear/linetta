// Package hwpx writes a manuscriptir.Doc as a Hangul document (#383 Phase 2):
// an OWPML (KS X 6101) package Hancom Office Hangul opens. Hangul is strict
// about a package's shape, so the writer does not compose one from the spec:
// it starts from a document Hangul itself saved (template/, see NOTICE.md),
// keeps every part as it is, appends the character shapes, paragraph shapes and
// named styles the manuscript needs to that document's header, and replaces
// only its body.
//
// Only archive/zip and the standard library: the engine stays pure Go.
package hwpx

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/xml"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/devlikebear/linetta/engine/internal/export/manuscriptir"
)

// MIME is the type a .hwpx is saved with, and the content of its mimetype entry.
const MIME = "application/hwp+zip"

//go:embed template/*.xml template/*.rdf
var templateFS embed.FS

func part(name string) string {
	b, err := templateFS.ReadFile("template/" + name)
	if err != nil {
		panic(fmt.Sprintf("hwpx: template part %s: %v", name, err))
	}
	return string(b)
}

// Options is how the document looks; the zero value is not usable, start from
// DefaultOptions.
type Options struct {
	Font                string
	SizePt              float64
	LineSpacingPct      int
	FirstLineIndent     bool
	PageBreakPerSection bool
	SceneBreak          string
	Illustrations       bool
	IllustrationLabel   string
	// Pictures, Cover, Contents and ContentsLabel are docx.Options'.
	Pictures      map[string]manuscriptir.Picture
	Cover         bool
	Contents      bool
	ContentsLabel string
	Created       time.Time
}

// DefaultOptions are Hangul's own defaults for a Korean manuscript: 함초롬바탕
// 10pt, 160% line spacing, first lines indented, each episode on a new page.
func DefaultOptions() Options {
	return Options{
		Font: templateFont, SizePt: 10, LineSpacingPct: 160, FirstLineIndent: true,
		PageBreakPerSection: true, SceneBreak: "* * *", IllustrationLabel: "삽화", ContentsLabel: "차례",
	}
}

// templateFont is the template's body font (font id 1 in every language).
const templateFont = "함초롬바탕"

// Write renders doc as a .hwpx.
func Write(doc manuscriptir.Doc, opts Options) ([]byte, error) {
	if opts.Created.IsZero() {
		opts.Created = time.Now()
	}
	w := &writer{opts: opts, base: int(opts.SizePt*100 + 0.5), chars: map[charShape]int{}, paras: map[paraShape]int{}}
	w.charBase = w.countIn(headerTemplate, "charProperties")
	w.paraBase = w.countIn(headerTemplate, "paraProperties")
	w.defineStyles()
	body, preview := w.body(doc)
	header, err := w.header()
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	// The mimetype entry comes first and is stored, not deflated: a reader
	// identifies the package by reading it at a fixed offset.
	mt, err := zw.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	if err != nil {
		return nil, err
	}
	if _, err := mt.Write([]byte(MIME)); err != nil {
		return nil, err
	}
	// The rest in the order Hangul writes them.
	for _, f := range []struct{ name, data string }{
		{"version.xml", part("version.xml")},
		{"Contents/header.xml", header},
		{"Contents/section0.xml", body},
		{"Preview/PrvText.txt", preview},
		{"settings.xml", part("settings.xml")},
		{"META-INF/container.rdf", part("container.rdf")},
		{"Contents/content.hpf", contentHPF(doc.Title, opts.Created, w.bins)},
		{"META-INF/container.xml", part("container.xml")},
		{"META-INF/manifest.xml", part("manifest.xml")},
	} {
		fw, err := zw.Create(f.name)
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write([]byte(f.data)); err != nil {
			return nil, err
		}
	}
	// The pictures last, as a Hangul-opened python-hwpx file has them.
	for _, bin := range w.bins {
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: "BinData/" + bin.file(), Method: zip.Store})
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write(bin.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

var headerTemplate = part("header.xml")

type charShape struct {
	height                          int
	bold, italic, underline, strike bool
}

// with is the shape with a run's own marks on top.
func (s charShape) with(r manuscriptir.Run) charShape {
	s.bold = s.bold || r.Bold
	s.italic = s.italic || r.Italic
	s.underline = s.underline || r.Underline || r.Href != ""
	s.strike = s.strike || r.Strike
	return s
}

type paraShape struct {
	align                                string // JUSTIFY, CENTER, LEFT
	indent, left, right, prev, next, pct int
	keepWithNext                         bool
}

type writer struct {
	opts               Options
	base               int // body text height, in hundredths of a point
	charBase, paraBase int // how many shapes the template header already defines
	chars              map[charShape]int
	paras              map[paraShape]int
	styles             [styleCount]style
	styleBase          int // how many styles the template header already defines
	// bins is each embedded picture once, in first-use order; binOf its
	// index by gallery id.
	bins  []binItem
	binOf map[string]int
}

// binItem is one picture in BinData/, named imageN as content.hpf lists it.
type binItem struct {
	id, ext, mime string
	data          []byte
}

func (b binItem) file() string { return b.id + "." + b.ext }

func (w *writer) bin(id string, pic manuscriptir.Picture) binItem {
	if w.binOf == nil {
		w.binOf = map[string]int{}
	}
	if i, ok := w.binOf[id]; ok {
		return w.bins[i]
	}
	item := binItem{id: fmt.Sprintf("image%d", len(w.bins)+1), ext: pic.Ext, mime: pic.MIME, data: pic.Data}
	w.binOf[id] = len(w.bins)
	w.bins = append(w.bins, item)
	return item
}

func (w *writer) countIn(header, list string) int {
	m := regexp.MustCompile(`<hh:` + list + ` itemCnt="(\d+)">`).FindStringSubmatch(header)
	if m == nil {
		panic("hwpx: template header has no " + list)
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

func (w *writer) charID(s charShape) int {
	if id, ok := w.chars[s]; ok {
		return id
	}
	id := w.charBase + len(w.chars)
	w.chars[s] = id
	return id
}

func (w *writer) paraID(s paraShape) int {
	if id, ok := w.paras[s]; ok {
		return id
	}
	id := w.paraBase + len(w.paras)
	w.paras[s] = id
	return id
}

// styleKind is one of the document's named styles. Every paragraph points at
// one, so whoever receives the manuscript restyles all of a kind at once.
type styleKind int

const (
	styleBody styleKind = iota
	styleHeading1
	styleHeading2
	styleHeading3
	styleQuote
	styleSceneBreak
	styleTitle
	styleContents
	stylePicture
	styleCaption
	styleList
	styleCode
	styleCount
)

// style is a named style and the shapes it stands for. A paragraph of the
// style uses these very shapes, so Hangul sees no local formatting on it;
// only a run's own marks and a deeper list or contents level differ.
type style struct {
	name, engName string
	para          paraShape
	char          charShape
}

func headingStyle(level int) styleKind {
	return styleHeading1 + styleKind(min(max(level, 1), 3)-1)
}

// defineStyles sets the styles for the options, and claims their shapes.
// Lengths are HWPUNIT, a hundredth of a point. The names match the DOCX
// writer's; the prefix keeps them apart from the template's own 본문, 캡션…,
// whose shapes know nothing of the options.
func (w *writer) defineStyles() {
	pct := w.opts.LineSpacingPct
	body := paraShape{align: "JUSTIFY", pct: pct}
	if w.opts.FirstLineIndent {
		body.indent = w.base // one character of the body size
	}
	text := charShape{height: w.base}
	heading := func(name, engName string, bump int) style {
		return style{name, engName, paraShape{align: "LEFT", prev: 1200, next: 600, pct: pct, keepWithNext: true}, charShape{height: w.base + bump, bold: true}}
	}
	w.styles = [styleCount]style{
		styleBody:       {"리네타 본문", "Linetta Body", body, text},
		styleHeading1:   heading("리네타 제목 1", "Linetta Heading 1", 600),
		styleHeading2:   heading("리네타 제목 2", "Linetta Heading 2", 300),
		styleHeading3:   heading("리네타 제목 3", "Linetta Heading 3", 100),
		styleQuote:      {"리네타 인용", "Linetta Quote", paraShape{align: "JUSTIFY", left: 2000, right: 2000, pct: pct}, charShape{height: w.base, italic: true}},
		styleSceneBreak: {"리네타 장면 구분", "Linetta Scene Break", paraShape{align: "CENTER", prev: 600, next: 600, pct: pct}, text},
		styleTitle:      {"리네타 표지 제목", "Linetta Title", paraShape{align: "CENTER", prev: 24000, next: 2400, pct: 100}, charShape{height: w.base*2 + 400, bold: true}},
		styleContents:   {"리네타 차례", "Linetta Contents", paraShape{align: "LEFT", pct: pct}, text},
		stylePicture:    {"리네타 그림", "Linetta Picture", paraShape{align: "CENTER", prev: 600, pct: 100}, text},
		styleCaption:    {"리네타 그림 설명", "Linetta Caption", paraShape{align: "CENTER", next: 600, pct: pct}, charShape{height: max(w.base-100, 600)}},
		styleList:       {"리네타 목록", "Linetta List", paraShape{align: "LEFT", left: 1500, pct: pct}, text},
		styleCode:       {"리네타 코드", "Linetta Code", paraShape{align: "LEFT", pct: pct}, text},
	}
	w.styleBase = w.countIn(headerTemplate, "styles")
	for _, s := range w.styles {
		w.paraID(s.para)
		w.charID(s.char)
	}
}

func (w *writer) styleID(k styleKind) int { return w.styleBase + int(k) }

// styleXML is the style as Hangul saves one a person added.
func (w *writer) styleXML(k styleKind) string {
	next := k
	switch k {
	case styleHeading1, styleHeading2, styleHeading3, styleSceneBreak, styleTitle, stylePicture, styleCaption:
		next = styleBody // what Enter starts after one of these
	}
	s := w.styles[k]
	return fmt.Sprintf(`<hh:style id="%d" type="PARA" name="%s" engName="%s" paraPrIDRef="%d" charPrIDRef="%d" nextStyleIDRef="%d" langID="1042" lockForm="0"/>`,
		w.styleID(k), attr(s.name), attr(s.engName), w.paraID(s.para), w.charID(s.char), w.styleID(next))
}

type paragraph struct {
	style     styleKind
	left      int // on top of the style's own left margin
	pageBreak bool
	runs      []manuscriptir.Run
	// pic, when set, is the paragraph's only content: a picture.
	pic *picRef
}

type picRef struct {
	bin           binItem
	width, height int // HWPUNIT
}

func (w *writer) body(doc manuscriptir.Doc) (section, preview string) {
	var paras []paragraph
	var lines []string
	// The cover and the contents each fill a page; the manuscript starts on
	// the next one.
	pendingBreak := false
	if w.opts.Cover {
		paras = append(paras, paragraph{style: styleTitle, runs: []manuscriptir.Run{{Text: doc.Title}}})
		lines = append(lines, doc.Title)
		pendingBreak = true
	}
	if entries := doc.Contents(2); w.opts.Contents && len(entries) > 0 {
		paras = append(paras, paragraph{style: styleHeading1, pageBreak: pendingBreak, runs: []manuscriptir.Run{{Text: w.opts.ContentsLabel}}})
		lines = append(lines, w.opts.ContentsLabel)
		for _, e := range entries {
			paras = append(paras, paragraph{style: styleContents, left: 1500 * (e.Level - 1), runs: []manuscriptir.Run{{Text: e.Heading}}})
			lines = append(lines, e.Heading)
		}
		pendingBreak = true
	}
	started, headingOnly := false, false
	for _, sec := range doc.Sections {
		breakBefore := false
		if w.opts.PageBreakPerSection && (sec.HoldsScenes || sec.Heading != "") {
			// Not before the first, nor right after a heading with nothing
			// under it: a part's title shares the page with its first episode.
			breakBefore = started && !headingOnly
			started = true
		}
		if pendingBreak {
			breakBefore, pendingBreak = true, false
		}
		headingOnly = sec.Heading != "" && len(sec.Blocks) == 0
		add := func(p paragraph) {
			if breakBefore {
				p.pageBreak, breakBefore = true, false
			}
			paras = append(paras, p)
			var sb strings.Builder
			for _, r := range p.runs {
				if r.Break {
					sb.WriteString(" ")
				} else {
					sb.WriteString(r.Text)
				}
			}
			lines = append(lines, sb.String())
		}
		if sec.Heading != "" {
			add(paragraph{style: headingStyle(sec.Level), runs: []manuscriptir.Run{{Text: sec.Heading}}})
		}
		for _, b := range sec.Blocks {
			switch b.Kind {
			case manuscriptir.Heading:
				add(paragraph{style: headingStyle(b.Level), runs: b.Runs})
			case manuscriptir.Quote:
				add(paragraph{style: styleQuote, runs: b.Runs})
			case manuscriptir.SceneBreak:
				add(paragraph{style: styleSceneBreak, runs: []manuscriptir.Run{{Text: w.opts.SceneBreak}}})
			case manuscriptir.ListItem:
				runs := b.Runs
				if b.Marker != "" {
					runs = append([]manuscriptir.Run{{Text: b.Marker + " "}}, runs...)
				}
				add(paragraph{style: styleList, left: 1500 * (max(b.Level, 1) - 1), runs: runs})
			case manuscriptir.CodeLine:
				add(paragraph{style: styleCode, runs: b.Runs})
			case manuscriptir.IllustrationPlaceholder:
				if pic, ok := w.opts.Pictures[b.ImageID]; ok && len(pic.Data) > 0 {
					wmm, hmm := pic.SizeMM(pictureMaxWMM, pictureMaxHMM)
					add(paragraph{style: stylePicture,
						pic: &picRef{bin: w.bin(b.ImageID, pic), width: mmToHWP(wmm), height: mmToHWP(hmm)}})
					if caption := strings.TrimSpace(b.Text()); caption != "" {
						add(paragraph{style: styleCaption, runs: []manuscriptir.Run{{Text: caption}}})
					}
					continue
				}
				if !w.opts.Illustrations {
					continue
				}
				text := fmt.Sprintf("[%s]", w.opts.IllustrationLabel)
				if caption := strings.TrimSpace(b.Text()); caption != "" {
					text = fmt.Sprintf("[%s: %s]", w.opts.IllustrationLabel, caption)
				}
				add(paragraph{style: styleSceneBreak, runs: []manuscriptir.Run{{Text: text}}})
			default:
				add(paragraph{style: styleBody, runs: b.Runs})
			}
		}
	}
	if len(paras) == 0 {
		paras = append(paras, paragraph{style: styleBody})
	}

	tmpl := part("section0.xml")
	open := tmpl[:strings.Index(tmpl, "<hs:sec ")]
	open += tmpl[len(open) : strings.Index(tmpl[len(open):], ">")+len(open)+1]
	secStart := strings.Index(tmpl, `<hp:run charPrIDRef="0"><hp:secPr`)
	secEnd := strings.Index(tmpl, `</hp:ctrl></hp:run>`) + len(`</hp:ctrl></hp:run>`)
	if secStart < 0 || secEnd < secStart {
		panic("hwpx: template section has no section properties")
	}
	secPr := tmpl[secStart:secEnd]

	var b strings.Builder
	b.WriteString(open)
	for i, p := range paras {
		pb := "0"
		if p.pageBreak {
			pb = "1"
		}
		st := w.styles[p.style]
		para := st.para
		para.left += p.left
		fmt.Fprintf(&b, `<hp:p id="%d" paraPrIDRef="%d" styleIDRef="%d" pageBreak="%s" columnBreak="0" merged="0">`, i, w.paraID(para), w.styleID(p.style), pb)
		if i == 0 {
			// The section's page settings ride on the first paragraph, as
			// Hangul writes them.
			b.WriteString(secPr)
		}
		wrote := false
		if p.pic != nil {
			fmt.Fprintf(&b, `<hp:run charPrIDRef="%d">`, w.charID(st.char))
			b.WriteString(picXML(1000000+i, *p.pic))
			b.WriteString(`</hp:run>`)
			wrote = true
		}
		for _, r := range p.runs {
			if r.Text == "" && !r.Break {
				continue
			}
			fmt.Fprintf(&b, `<hp:run charPrIDRef="%d"><hp:t>`, w.charID(st.char.with(r)))
			if r.Break {
				b.WriteString(`<hp:lineBreak/>`)
			} else {
				b.WriteString(textXML(r.Text))
			}
			b.WriteString(`</hp:t></hp:run>`)
			wrote = true
		}
		if !wrote {
			fmt.Fprintf(&b, `<hp:run charPrIDRef="%d"><hp:t/></hp:run>`, w.charID(st.char))
		}
		b.WriteString(`</hp:p>`)
	}
	b.WriteString(`</hs:sec>`)

	// Preview/PrvText.txt: the opening text, as the file browser shows it.
	pv := strings.Join(lines, "\r\n")
	if r := []rune(pv); len(r) > 1000 {
		pv = string(r[:1000])
	}
	return b.String(), pv + "\r\n"
}

// The most a picture may take, in millimetres: the A4 text block, less a
// little.
const (
	pictureMaxWMM = 150
	pictureMaxHMM = 200
)

// mmToHWP is millimetres in HWPUNIT, 7200 to the inch.
func mmToHWP(mm float64) int { return int(mm*7200/25.4 + 0.5) }

// picXML is a picture set inline, as one character of its paragraph, in the
// shape python-hwpx's add_picture writes and Hangul opens.
func picXML(id int, p picRef) string {
	w, h := p.width, p.height
	return fmt.Sprintf(`<hp:pic textWrap="SQUARE" textFlow="BOTH_SIDES" reverse="0" id="%[1]d" zOrder="0" numberingType="PICTURE" lock="0" dropcapstyle="None" href="" groupLevel="0" instid="%[1]d">`+
		`<hp:offset x="0" y="0"/><hp:orgSz width="%[2]d" height="%[3]d"/><hp:curSz width="%[2]d" height="%[3]d"/><hp:flip horizontal="0" vertical="0"/>`+
		`<hp:rotationInfo angle="0" centerX="%[4]d" centerY="%[5]d" rotateimage="1"/>`+
		`<hp:renderingInfo><hc:transMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/><hc:scaMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/><hc:rotMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/></hp:renderingInfo>`+
		`<hp:imgRect><hc:pt0 x="0" y="0"/><hc:pt1 x="%[2]d" y="0"/><hc:pt2 x="%[2]d" y="%[3]d"/><hc:pt3 x="0" y="%[3]d"/></hp:imgRect>`+
		`<hp:imgClip left="0" right="%[2]d" top="0" bottom="%[3]d"/><hp:inMargin left="0" right="0" top="0" bottom="0"/><hp:imgDim dimwidth="%[2]d" dimheight="%[3]d"/>`+
		`<hc:img binaryItemIDRef="%[6]s" bright="0" contrast="0" effect="REAL_PIC" alpha="0"/><hp:effects/>`+
		`<hp:sz width="%[2]d" height="%[3]d" widthRelTo="ABSOLUTE" heightRelTo="ABSOLUTE" protect="0"/>`+
		`<hp:pos treatAsChar="1" affectLSpacing="0" flowWithText="1" allowOverlap="0" holdAnchorAndSO="0" vertRelTo="PARA" horzRelTo="COLUMN" vertAlign="TOP" horzAlign="CENTER" vertOffset="0" horzOffset="0"/>`+
		`<hp:outMargin left="0" right="0" top="0" bottom="0"/><hp:shapeComment/></hp:pic>`,
		id, w, h, w/2, h/2, p.bin.id)
}

// textXML escapes text for an hp:t element. A tab becomes Hangul's tab
// element; a control character XML cannot hold is dropped, and a stray line
// break inside a run reads as a space.
func textXML(s string) string {
	var out strings.Builder
	parts := strings.Split(s, "\t")
	for i, piece := range parts {
		if i > 0 {
			out.WriteString(`<hp:tab/>`)
		}
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(strings.Map(func(r rune) rune {
			switch {
			case r == '\n' || r == '\r':
				return ' '
			case r < 0x20:
				return -1
			}
			return r
		}, piece)))
		out.Write(b.Bytes())
	}
	return out.String()
}

var (
	charPrTemplate = regexp.MustCompile(`(?s)<hh:charPr id="0".*?</hh:charPr>`).FindString(headerTemplate)
	paraPrTemplate = regexp.MustCompile(`(?s)<hh:paraPr id="0".*?</hh:paraPr>`).FindString(headerTemplate)
)

// header is the template's header with the writer's shapes and styles appended
// and the body font swapped in.
func (w *writer) header() (string, error) {
	if charPrTemplate == "" || paraPrTemplate == "" {
		return "", fmt.Errorf("hwpx: template header has no shape 0 to copy")
	}
	h := headerTemplate
	if f := strings.TrimSpace(w.opts.Font); f != "" && f != templateFont {
		h = strings.ReplaceAll(h, `<hh:font id="1" face="`+templateFont+`"`, `<hh:font id="1" face="`+attr(f)+`"`)
	}

	type entry struct {
		id  int
		xml string
	}
	var chars []entry
	for s, id := range w.chars {
		chars = append(chars, entry{id, charPr(id, s)})
	}
	var paras []entry
	for s, id := range w.paras {
		paras = append(paras, entry{id, paraPr(id, s)})
	}
	sort.Slice(chars, func(i, j int) bool { return chars[i].id < chars[j].id })
	sort.Slice(paras, func(i, j int) bool { return paras[i].id < paras[j].id })

	appendTo := func(h, list string, base int, items []entry) string {
		var b strings.Builder
		for _, e := range items {
			b.WriteString(e.xml)
		}
		h = strings.Replace(h, `</hh:`+list+`>`, b.String()+`</hh:`+list+`>`, 1)
		return strings.Replace(h, fmt.Sprintf(`<hh:%s itemCnt="%d">`, list, base),
			fmt.Sprintf(`<hh:%s itemCnt="%d">`, list, base+len(items)), 1)
	}
	h = appendTo(h, "charProperties", w.charBase, chars)
	h = appendTo(h, "paraProperties", w.paraBase, paras)
	var styles []entry
	for k := range styleCount {
		styles = append(styles, entry{w.styleID(k), w.styleXML(k)})
	}
	h = appendTo(h, "styles", w.styleBase, styles)
	return h, nil
}

func charPr(id int, s charShape) string {
	x := strings.Replace(charPrTemplate, `<hh:charPr id="0" height="1000"`, fmt.Sprintf(`<hh:charPr id="%d" height="%d"`, id, s.height), 1)
	var marks string
	if s.italic {
		marks += `<hh:italic/>`
	}
	if s.bold {
		marks += `<hh:bold/>`
	}
	if marks != "" {
		// In the schema's order: after offset, before underline.
		x = strings.Replace(x, `<hh:underline `, marks+`<hh:underline `, 1)
	}
	if s.underline {
		x = strings.Replace(x, `<hh:underline type="NONE"`, `<hh:underline type="BOTTOM"`, 1)
	}
	if s.strike {
		x = strings.Replace(x, `<hh:strikeout shape="NONE"`, `<hh:strikeout shape="SOLID"`, 1)
	}
	return x
}

func paraPr(id int, s paraShape) string {
	x := strings.Replace(paraPrTemplate, `<hh:paraPr id="0"`, fmt.Sprintf(`<hh:paraPr id="%d"`, id), 1)
	x = strings.Replace(x, `horizontal="JUSTIFY"`, `horizontal="`+s.align+`"`, 1)
	if s.keepWithNext {
		x = strings.Replace(x, `keepWithNext="0"`, `keepWithNext="1"`, 1)
	}
	// The margins and line spacing appear twice, in the switch's case and
	// its default; both say the same.
	for _, m := range []struct {
		name  string
		value int
	}{{"intent", s.indent}, {"left", s.left}, {"right", s.right}, {"prev", s.prev}, {"next", s.next}} {
		x = strings.ReplaceAll(x, `<hc:`+m.name+` value="0" unit="HWPUNIT"/>`,
			fmt.Sprintf(`<hc:%s value="%d" unit="HWPUNIT"/>`, m.name, m.value))
	}
	return strings.ReplaceAll(x, `<hh:lineSpacing type="PERCENT" value="160"`,
		fmt.Sprintf(`<hh:lineSpacing type="PERCENT" value="%d"`, s.pct))
}

func attr(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// contentHPF is the package manifest, with the work's title, today's date and
// the pictures in BinData/. Hangul finds a picture through this manifest
// alone; the header lists none, as Hangul's own files do.
func contentHPF(title string, created time.Time, bins []binItem) string {
	var items strings.Builder
	for _, bin := range bins {
		fmt.Fprintf(&items, `<opf:item id="%s" href="BinData/%s" media-type="%s" isEmbeded="1"/>`, bin.id, bin.file(), bin.mime)
	}
	stamp := created.UTC().Format("2006-01-02T15:04:05Z")
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes" ?>` +
		`<opf:package xmlns:ha="http://www.hancom.co.kr/hwpml/2011/app" xmlns:hp="http://www.hancom.co.kr/hwpml/2011/paragraph" ` +
		`xmlns:hp10="http://www.hancom.co.kr/hwpml/2016/paragraph" xmlns:hs="http://www.hancom.co.kr/hwpml/2011/section" ` +
		`xmlns:hc="http://www.hancom.co.kr/hwpml/2011/core" xmlns:hh="http://www.hancom.co.kr/hwpml/2011/head" ` +
		`xmlns:hhs="http://www.hancom.co.kr/hwpml/2011/history" xmlns:hm="http://www.hancom.co.kr/hwpml/2011/master-page" ` +
		`xmlns:hpf="http://www.hancom.co.kr/schema/2011/hpf" xmlns:dc="http://purl.org/dc/elements/1.1/" ` +
		`xmlns:opf="http://www.idpf.org/2007/opf/" xmlns:ooxmlchart="http://www.hancom.co.kr/hwpml/2016/ooxmlchart" ` +
		`xmlns:hwpunitchar="http://www.hancom.co.kr/hwpml/2016/HwpUnitChar" xmlns:epub="http://www.idpf.org/2007/ops" ` +
		`xmlns:config="urn:oasis:names:tc:opendocument:xmlns:config:1.0" version="" unique-identifier="" id="">` +
		`<opf:metadata><opf:title>` + attr(title) + `</opf:title><opf:language>ko</opf:language>` +
		`<opf:meta name="creator" content="text"/><opf:meta name="subject" content="text"/>` +
		`<opf:meta name="description" content="text"/><opf:meta name="lastsaveby" content="text">Linetta</opf:meta>` +
		`<opf:meta name="CreatedDate" content="text">` + stamp + `</opf:meta>` +
		`<opf:meta name="ModifiedDate" content="text">` + stamp + `</opf:meta>` +
		`<opf:meta name="date" content="text">` + stamp + `</opf:meta><opf:meta name="keyword" content="text"/></opf:metadata>` +
		`<opf:manifest><opf:item id="header" href="Contents/header.xml" media-type="application/xml"/>` +
		`<opf:item id="section0" href="Contents/section0.xml" media-type="application/xml"/>` +
		`<opf:item id="settings" href="settings.xml" media-type="application/xml"/>` + items.String() + `</opf:manifest>` +
		`<opf:spine><opf:itemref idref="header" linear="yes"/><opf:itemref idref="section0" linear="yes"/></opf:spine></opf:package>`
}
