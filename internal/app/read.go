package app

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/imranbru99/interview-practice-app-source-code/internal/platform"
)

const maxText = 40000 // characters kept from a CV or a job post

// readFile returns the text of a TXT, DOCX or PDF file.
func readFile(name string, b []byte) (string, error) {
	var s string
	var err error
	switch {
	case bytes.HasPrefix(b, []byte("%PDF")):
		s, err = readPDF(b)
	case bytes.HasPrefix(b, []byte("PK\x03\x04")):
		s, err = readDOCX(b)
	case slices.Contains([]string{".txt", ".md", ""}, strings.ToLower(path.Ext(name))):
		if !utf8.Valid(b) {
			return "", platform.UserError("Save the text file as UTF-8 and try again.")
		}
		s = strings.TrimPrefix(string(b), "\ufeff")
	default:
		return "", platform.UserError("Use a TXT, DOCX or PDF file, or paste the text.")
	}
	if err != nil {
		return "", err
	}
	s = tidyText(s)
	if utf8.RuneCountInString(s) < 20 {
		return "", platform.UserError("No text was found in this file. A scanned page is a picture: paste the text instead.")
	}
	return s, nil
}

var gaps = regexp.MustCompile(`[ \t\x{a0}]+`)
var manyLines = regexp.MustCompile(`\n{3,}`)

func tidyText(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"))
	ls := strings.Split(gaps.ReplaceAllString(s, " "), "\n")
	for i := range ls {
		ls[i] = strings.TrimSpace(ls[i])
	}
	s = strings.TrimSpace(manyLines.ReplaceAllString(strings.Join(ls, "\n"), "\n\n"))
	if r := []rune(s); len(r) > maxText {
		s = string(r[:maxText])
	}
	return s
}

func readDOCX(b []byte) (string, error) {
	bad := platform.UserError("This is not a Word document that can be read. Save it as DOCX or paste the text.")
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return "", bad
	}
	for _, f := range z.File {
		if f.Name != "word/document.xml" {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return "", bad
		}
		defer r.Close()
		var out strings.Builder
		d, inText := xml.NewDecoder(io.LimitReader(r, 20<<20)), false
		for {
			t, err := d.Token()
			if errors.Is(err, io.EOF) {
				return out.String(), nil
			}
			if err != nil {
				return "", bad
			}
			switch x := t.(type) {
			case xml.StartElement:
				switch x.Name.Local {
				case "t":
					inText = true
				case "tab":
					out.WriteByte('\t')
				case "br", "cr":
					out.WriteByte('\n')
				}
			case xml.EndElement:
				switch x.Name.Local {
				case "t":
					inText = false
				case "p":
					out.WriteByte('\n')
				case "tc":
					out.WriteByte('\t')
				}
			case xml.CharData:
				if inText {
					out.Write(x)
				}
			}
		}
	}
	return "", bad
}

// A small PDF reader. It handles the text of ordinary exported CVs: compressed streams,
// object streams, ToUnicode maps and the standard one-byte encodings. It does not read pictures.
type pdf struct {
	objs map[int][]byte
	left int // bytes that may still be unpacked
}

var (
	objHead  = regexp.MustCompile(`(\d+)\s+\d+\s+obj\b`)
	refForm  = regexp.MustCompile(`(\d+)\s+\d+\s+R`)
	kidsForm = regexp.MustCompile(`(?s)/Kids\s*\[(.*?)\]`)
	pageForm = regexp.MustCompile(`/Type\s*/Page\b[^s]`)
	fontRef  = regexp.MustCompile(`/([^\s/<>\[\]()]+)\s+(\d+)\s+\d+\s+R`)
)

func readPDF(b []byte) (string, error) {
	if bytes.Contains(b, []byte("/Encrypt")) {
		return "", platform.UserError("This PDF is protected. Save it without a password or paste the text.")
	}
	p := &pdf{objs: map[int][]byte{}, left: 40 << 20}
	at := 0
	for {
		m := objHead.FindSubmatchIndex(b[at:])
		if m == nil {
			break
		}
		n, _ := strconv.Atoi(string(b[at+m[2] : at+m[3]]))
		from := at + m[1]
		to := objEnd(b, from)
		p.objs[n] = b[from:to]
		at = to
	}
	for _, o := range p.objs {
		if dict := p.dict(o); has(dict, "/Type", "/ObjStm") {
			first, count, data := p.num(dict, "/First"), p.num(dict, "/N"), p.stream(o)
			if first <= 0 || first > len(data) {
				continue
			}
			heads := strings.Fields(string(data[:first]))
			for i := 0; i < count && i*2+1 < len(heads); i++ {
				n, _ := strconv.Atoi(heads[i*2])
				from, _ := strconv.Atoi(heads[i*2+1])
				to := len(data) - first
				if i*2+3 < len(heads) {
					to, _ = strconv.Atoi(heads[i*2+3])
				}
				if from >= 0 && from <= to && first+to <= len(data) {
					p.objs[n] = data[first+from : first+to]
				}
			}
		}
	}
	var out strings.Builder
	for _, n := range p.pages() {
		p.page(p.objs[n], &out)
		out.WriteString("\n\n")
		if out.Len() > 4*maxText {
			break
		}
	}
	return out.String(), nil
}

// objEnd finds the end of an object without being misled by the bytes of its stream.
func objEnd(b []byte, from int) int {
	end := bytes.Index(b[from:], []byte("endobj"))
	st := bytes.Index(b[from:], []byte("stream"))
	if st >= 0 && (end < 0 || st < end) {
		if es := bytes.Index(b[from+st:], []byte("endstream")); es >= 0 {
			after := from + st + es
			if e := bytes.Index(b[after:], []byte("endobj")); e >= 0 {
				return after + e
			}
			return min(len(b), after+9)
		}
	}
	if end < 0 {
		return len(b)
	}
	return from + end
}

func (p *pdf) dict(o []byte) []byte {
	if i := bytes.Index(o, []byte("stream")); i >= 0 {
		return o[:i]
	}
	return o
}

func has(d []byte, key, val string) bool {
	return regexp.MustCompile(regexp.QuoteMeta(key) + `\s*` + regexp.QuoteMeta(val) + `\b`).Match(d)
}

func (p *pdf) num(d []byte, key string) int {
	m := regexp.MustCompile(regexp.QuoteMeta(key) + `\s+(\d+)`).FindSubmatch(d)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n
}

func (p *pdf) stream(o []byte) []byte {
	i := bytes.Index(o, []byte("stream"))
	if i < 0 {
		return nil
	}
	d, s := o[:i], o[i+6:]
	s = bytes.TrimPrefix(bytes.TrimPrefix(s, []byte("\r")), []byte("\n"))
	if e := bytes.LastIndex(s, []byte("endstream")); e >= 0 {
		s = s[:e]
	}
	if !bytes.Contains(d, []byte("/Filter")) {
		return s
	}
	if !bytes.Contains(d, []byte("/FlateDecode")) || p.left <= 0 {
		return nil
	}
	z, err := zlib.NewReader(bytes.NewReader(s))
	if err != nil {
		return nil
	}
	out, _ := io.ReadAll(io.LimitReader(z, int64(p.left)))
	p.left -= len(out)
	return out
}

// pages lists the page objects in reading order.
func (p *pdf) pages() []int {
	out, seen := []int{}, map[int]bool{}
	var walk func(n int)
	walk = func(n int) {
		if seen[n] || len(out) > 60 {
			return
		}
		seen[n] = true
		d := p.dict(p.objs[n])
		if m := kidsForm.FindSubmatch(d); m != nil {
			for _, r := range refForm.FindAllSubmatch(m[1], -1) {
				k, _ := strconv.Atoi(string(r[1]))
				walk(k)
			}
		} else if pageForm.Match(append(slices.Clone(d), ' ')) {
			out = append(out, n)
		}
	}
	keys := []int{}
	for n := range p.objs {
		keys = append(keys, n)
	}
	slices.Sort(keys)
	for _, n := range keys {
		if d := p.dict(p.objs[n]); has(d, "/Type", "/Pages") && !bytes.Contains(d, []byte("/Parent")) {
			walk(n)
		}
	}
	if len(out) == 0 {
		for _, n := range keys {
			walk(n)
		}
	}
	return out
}

// follow returns the value of a key: the referred object, or the text after the key.
func (p *pdf) follow(d []byte, key string) []byte {
	i := bytes.Index(d, []byte(key))
	if i < 0 {
		return nil
	}
	v := bytes.TrimLeft(d[i+len(key):], " \r\n\t")
	if m := refForm.FindSubmatchIndex(v); m != nil && m[0] == 0 {
		n, _ := strconv.Atoi(string(v[m[2]:m[3]]))
		return p.objs[n]
	}
	return v
}

type font struct {
	wide bool
	uni  map[int]string
}

func (p *pdf) page(o []byte, out *strings.Builder) {
	d := p.dict(o)
	res := p.follow(d, "/Resources")
	if par := d; res == nil {
		for i := 0; i < 8 && res == nil && par != nil; i++ {
			par = p.dict(p.follow(par, "/Parent"))
			res = p.follow(par, "/Resources")
		}
	}
	fonts := map[string]*font{}
	if fd := p.follow(res, "/Font"); fd != nil {
		if e := bytes.Index(fd, []byte(">>")); e >= 0 {
			fd = fd[:e]
		}
		for _, m := range fontRef.FindAllSubmatch(fd, -1) {
			n, _ := strconv.Atoi(string(m[2]))
			fo := p.objs[n]
			f := &font{wide: bytes.Contains(fo, []byte("/Type0")), uni: map[int]string{}}
			if u := p.follow(fo, "/ToUnicode"); u != nil {
				readCMap(p.stream(u), f)
			}
			fonts[string(m[1])] = f
		}
	}
	i := bytes.Index(d, []byte("/Contents"))
	if i < 0 {
		return
	}
	v := bytes.TrimLeft(d[i+9:], " \r\n\t")
	refs := refForm.FindAllSubmatch(v, 1)
	if len(v) > 0 && v[0] == '[' {
		if e := bytes.IndexByte(v, ']'); e > 0 {
			refs = refForm.FindAllSubmatch(v[:e], -1)
		}
	}
	body := []byte{}
	for _, r := range refs {
		n, _ := strconv.Atoi(string(r[1]))
		body = append(append(body, p.stream(p.objs[n])...), '\n')
	}
	drawText(body, fonts, out)
}

var hexPart = regexp.MustCompile(`<([0-9A-Fa-f\s]*)>`)

func readCMap(b []byte, f *font) {
	text := func(h string) string {
		h = strings.Join(strings.Fields(h), "")
		u := []uint16{}
		for i := 0; i+4 <= len(h); i += 4 {
			n, _ := strconv.ParseUint(h[i:i+4], 16, 16)
			u = append(u, uint16(n))
		}
		return string(utf16.Decode(u))
	}
	s := string(b)
	for _, part := range strings.Split(s, "beginbfchar")[1:] {
		part, _, _ = strings.Cut(part, "endbfchar")
		m := hexPart.FindAllStringSubmatch(part, -1)
		for i := 0; i+1 < len(m); i += 2 {
			n, _ := strconv.ParseInt(m[i][1], 16, 32)
			f.uni[int(n)] = text(m[i+1][1])
		}
	}
	for _, part := range strings.Split(s, "beginbfrange")[1:] {
		part, _, _ = strings.Cut(part, "endbfrange")
		for _, line := range strings.Split(part, "\n") {
			m := hexPart.FindAllStringSubmatch(line, -1)
			if len(m) < 3 {
				continue
			}
			lo, _ := strconv.ParseInt(m[0][1], 16, 32)
			hi, _ := strconv.ParseInt(m[1][1], 16, 32)
			if strings.Contains(line, "[") {
				for i, x := range m[2:] {
					f.uni[int(lo)+i] = text(x[1])
				}
				continue
			}
			r := []rune(text(m[2][1]))
			for c := lo; c <= hi && c-lo < 70000 && len(r) > 0; c++ {
				q := slices.Clone(r)
				q[len(q)-1] += rune(c - lo)
				f.uni[int(c)] = string(q)
			}
		}
	}
}

// winExtra maps the bytes 0x80 to 0x9f of the common Windows encoding.
var winExtra = []rune("€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–\u2014˜™š›œ\u009džŸ")

func (f *font) text(b []byte) string {
	var s strings.Builder
	if f != nil && f.wide {
		for i := 0; i+1 < len(b); i += 2 {
			s.WriteString(f.uni[int(b[i])<<8|int(b[i+1])])
		}
		return s.String()
	}
	for _, c := range b {
		if f != nil {
			if u, ok := f.uni[int(c)]; ok {
				s.WriteString(u)
				continue
			}
		}
		if c >= 0x80 && c < 0xa0 {
			s.WriteRune(winExtra[c-0x80])
		} else {
			s.WriteRune(rune(c))
		}
	}
	return s.String()
}

// drawText follows the text operators of a page and starts a new line when the position moves down or up.
func drawText(b []byte, fonts map[string]*font, out *strings.Builder) {
	var f *font
	type arg struct {
		s   []byte
		n   float64
		str bool
	}
	args, inArr, arr := []arg{}, false, []arg{}
	y, lastY, x, lastX, size, lead, scaleY, newLine := 0.0, -1e9, 0.0, -1e9, 10.0, 0.0, 1.0, false
	name := ""
	show := func(parts []arg) {
		var s strings.Builder
		for _, a := range parts {
			if a.str {
				s.WriteString(f.text(a.s))
			} else if a.n < -180 {
				s.WriteByte(' ')
			}
		}
		if s.Len() == 0 {
			return
		}
		if d := y - lastY; lastY != -1e9 && (d > size*scaleY*.45 || d < -size*scaleY*.45) {
			out.WriteByte('\n')
			if d < -size*scaleY*2.2 {
				out.WriteByte('\n')
			}
		} else if newLine && x > lastX+.5 {
			if t := out.String(); t != "" && !strings.HasSuffix(t[max(0, len(t)-1):], " ") && (x-lastX) > size*scaleY*1.1 {
				out.WriteByte(' ')
			}
		}
		out.WriteString(s.String())
		// the width of glyphs is not read; half the font size per letter is a fair guess
		lastY, lastX, newLine = y, x+float64(utf8.RuneCountInString(s.String()))*size*scaleY*.42, false
	}
	n := func(i int) float64 {
		if i = len(args) - i; i >= 0 && i < len(args) {
			return args[i].n
		}
		return 0
	}
	push := func(a arg) {
		if inArr {
			arr = append(arr, a)
		} else {
			args = append(args, a)
		}
	}
	for i := 0; i < len(b) && out.Len() < 8*maxText; {
		c := b[i]
		switch {
		case c == '(':
			s, j := pdfString(b, i)
			push(arg{s: s, str: true})
			i = j
		case c == '<' && i+1 < len(b) && b[i+1] != '<':
			e := bytes.IndexByte(b[i:], '>')
			if e < 0 {
				return
			}
			h := strings.Join(strings.Fields(string(b[i+1:i+e])), "")
			if len(h)%2 == 1 {
				h += "0"
			}
			s := []byte{}
			for k := 0; k < len(h); k += 2 {
				v, _ := strconv.ParseUint(h[k:k+2], 16, 8)
				s = append(s, byte(v))
			}
			push(arg{s: s, str: true})
			i += e + 1
		case c == '[':
			inArr, arr = true, []arg{}
			i++
		case c == ']':
			inArr = false
			i++
		case c == '/':
			j := i + 1
			for j < len(b) && !bytes.ContainsRune([]byte(" \r\n\t/<>[]()"), rune(b[j])) {
				j++
			}
			name = string(b[i+1 : j])
			i = j
		case c == '-' || c == '.' || c == '+' || c >= '0' && c <= '9':
			j := i + 1
			for j < len(b) && (b[j] == '.' || b[j] == '-' || b[j] >= '0' && b[j] <= '9') {
				j++
			}
			v, _ := strconv.ParseFloat(string(b[i:j]), 64)
			push(arg{n: v})
			i = j
		case c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '\'' || c == '"':
			j := i + 1
			for j < len(b) && (b[j] >= 'A' && b[j] <= 'Z' || b[j] >= 'a' && b[j] <= 'z' || b[j] == '*' || b[j] >= '0' && b[j] <= '9') {
				j++
			}
			op := string(b[i:j])
			i = j
			switch op {
			case "BT":
				x, y, scaleY, newLine = 0, 0, 1, true
			case "Tf":
				f, size = fonts[name], max(1, n(1))
			case "TL":
				lead = n(1)
			case "Tm":
				x, y, scaleY, newLine = n(2), n(1), n(3), true
				if scaleY < 0 {
					scaleY = -scaleY
				}
				if scaleY == 0 {
					scaleY = 1
				}
			case "Td", "TD":
				x, y, newLine = x+n(2)*scaleY, y+n(1)*scaleY, true
				if op == "TD" {
					lead = -n(1)
				}
			case "T*", "'", "\"":
				y -= lead * scaleY
				if op != "T*" {
					show(args[max(0, len(args)-1):])
				}
			case "Tj":
				show(args)
			case "TJ":
				show(arr)
			case "BI":
				if e := bytes.Index(b[i:], []byte("EI")); e >= 0 {
					i += e + 2
				}
			}
			args = args[:0]
		default:
			i++
		}
	}
}

func pdfString(b []byte, i int) ([]byte, int) {
	out, depth := []byte{}, 0
	for ; i < len(b); i++ {
		switch c := b[i]; c {
		case '(':
			if depth++; depth > 1 {
				out = append(out, c)
			}
		case ')':
			if depth--; depth == 0 {
				return out, i + 1
			}
			out = append(out, c)
		case '\\':
			i++
			if i >= len(b) {
				return out, i
			}
			switch e := b[i]; e {
			case 'n':
				out = append(out, '\n')
			case 'r', '\n':
			case 't':
				out = append(out, '\t')
			case 'b', 'f':
			default:
				if e >= '0' && e <= '7' {
					v, k := 0, 0
					for k < 3 && i < len(b) && b[i] >= '0' && b[i] <= '7' {
						v, k, i = v*8+int(b[i]-'0'), k+1, i+1
					}
					i--
					out = append(out, byte(v))
				} else {
					out = append(out, e)
				}
			}
		default:
			out = append(out, c)
		}
	}
	return out, i
}
