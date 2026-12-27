package amll

import (
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"mygo-music/internal/music"
)

var errTiming = errors.New("invalid AMLL timing")

func milliseconds(value string) (int64, error) {
	parts := strings.Split(value, ":")
	if len(parts) > 3 {
		return 0, errTiming
	}
	var ms int64
	for _, field := range parts[:len(parts)-1] {
		n, err := strconv.ParseUint(field, 10, 16)
		if err != nil {
			return 0, errTiming
		}
		ms = ms*60 + int64(n)*60000
	}
	last := parts[len(parts)-1]
	if !strings.HasSuffix(last, "s") {
		last += "s"
	}
	duration, err := time.ParseDuration(last)
	if err != nil || duration < 0 || ms+duration.Milliseconds() > 2147483647 {
		return 0, errTiming
	}
	return ms + duration.Milliseconds(), nil
}

func attr(e xml.StartElement, key string) string {
	for _, a := range e.Attr {
		if a.Name.Local == key {
			return a.Value
		}
	}
	return ""
}

func timing(e xml.StartElement) (int64, int64, error) {
	start, err := milliseconds(attr(e, "begin"))
	if err != nil {
		return 0, 0, err
	}
	var end int64
	if dur := attr(e, "dur"); dur != "" && attr(e, "end") == "" {
		end, err = milliseconds(dur)
		end += start
	} else {
		end, err = milliseconds(attr(e, "end"))
	}
	if err != nil || end <= start || end > 2147483647 {
		return 0, 0, errTiming
	}
	return start, end, nil
}

// 逐词 span 之间的普通空格属于正文；XML 缩进、译文和背景声不参与主唱扫字。
type vocal struct {
	text               strings.Builder
	words              []music.LyricWord
	translation, roman string
	bg                 []music.LyricVocal
}

func (v *vocal) read(d *xml.Decoder, depth int) error {
	if depth > 24 {
		return errors.New("AMLL span nesting too deep")
	}
	for {
		token, err := d.Token()
		if err != nil {
			return err
		}
		switch e := token.(type) {
		case xml.EndElement:
			return nil
		case xml.CharData:
			s := string(e)
			if strings.ContainsAny(s, "\n\r\t") && strings.TrimSpace(s) == "" {
				continue
			}
			v.text.WriteString(s)
			if n := len(v.words); n > 0 {
				v.words[n-1].Text += s
			}
		case xml.StartElement:
			if ruby := attr(e, "ruby"); ruby == "text" || ruby == "textContainer" {
				if err := d.Skip(); err != nil {
					return err
				}
				continue
			}
			role := attr(e, "role")
			if role == "" && attr(e, "begin") == "" {
				if err := v.read(d, depth+1); err != nil {
					return err
				}
				continue
			}
			var child vocal
			if err := child.read(d, depth+1); err != nil {
				return err
			}
			raw := child.text.String()
			switch role {
			case "x-translation":
				if v.translation == "" || strings.HasPrefix(attr(e, "lang"), "zh") {
					v.translation = strings.TrimSpace(raw)
				}
			case "x-roman":
				v.roman = strings.TrimSpace(raw)
			case "x-bg":
				start, end, err := child.bounds(e)
				if err != nil {
					return err
				}
				v.bg = append(v.bg, music.LyricVocal{Text: strings.TrimSpace(raw), Start: start, End: end, AgentID: attr(e, "agent"), Translation: child.translation, Words: child.words})
			default:
				if raw == "" {
					continue
				}
				start, end, err := timing(e)
				if err != nil {
					return err
				}
				v.text.WriteString(raw)
				// 没有时间的前缀、标点附到相邻词，保存后拼回的正文必须一致。
				if len(v.words) == 0 {
					raw = v.text.String()
				}
				v.words = append(v.words, music.LyricWord{Start: start, End: end, Text: raw})
			}
		}
	}
}

func (v *vocal) bounds(e xml.StartElement) (int64, int64, error) {
	if len(v.words) == 0 {
		return timing(e)
	}
	start, end := v.words[0].Start, v.words[0].End
	explicit := attr(e, "begin") != ""
	if explicit {
		var err error
		start, end, err = timing(e)
		if err != nil {
			return 0, 0, err
		}
	}
	for _, w := range v.words {
		if explicit && (w.Start < start || w.End > end) {
			return 0, 0, errTiming
		}
		start, end = min(start, w.Start), max(end, w.End)
	}
	return start, end, nil
}

func parse(data string) (*music.Lyrics, error) {
	d := xml.NewDecoder(strings.NewReader(strings.TrimPrefix(data, "\ufeff")))
	translations, roman := map[string]string{}, map[string]string{}
	var notes map[string]string
	var result music.Lyrics
	var parts []string
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch e := token.(type) {
		case xml.EndElement:
			switch e.Name.Local {
			case "div":
				parts = parts[:len(parts)-1]
			case "translation", "transliteration":
				notes = nil
			}
		case xml.StartElement:
			switch e.Name.Local {
			case "translation":
				notes = translations
			case "transliteration":
				notes = roman
			case "text":
				if key := attr(e, "for"); notes != nil && key != "" {
					var note vocal
					if err := note.read(d, 0); err != nil {
						return nil, err
					}
					if notes[key] == "" {
						notes[key] = strings.TrimSpace(note.text.String())
					}
				}
			case "div":
				part := attr(e, "song-part")
				if part == "" {
					part = attr(e, "songPart")
				}
				parts = append(parts, part)
			case "p":
				var v vocal
				if err := v.read(d, 0); err != nil {
					return nil, err
				}
				if strings.TrimSpace(v.text.String()) == "" {
					continue
				}
				start, end, err := v.bounds(e)
				if err != nil {
					return nil, err
				}
				line := music.LyricLine{Start: start, End: end, AgentID: attr(e, "agent"), Text: v.text.String(), Words: v.words, BackgroundVocals: v.bg, Translation: v.translation, Romanization: v.roman}
				if len(parts) > 0 {
					line.SongPart = parts[len(parts)-1]
				}
				key := attr(e, "key")
				if line.Translation == "" {
					line.Translation = translations[key]
				}
				if line.Romanization == "" {
					line.Romanization = roman[key]
				}
				result.Lines = append(result.Lines, line)
			}
		}
	}
	if len(result.Lines) == 0 {
		return nil, errors.New("no timed AMLL lines")
	}
	return &result, nil
}
