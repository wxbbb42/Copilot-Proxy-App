package sse

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/jsonx"
)

type Event struct {
	Lines      []string
	Separator  string
	Raw        string
	LineEnding string
	Suffix     string
}

func (e Event) Data() (object, string) {
	data := []string{}
	name := ""
	for _, line := range e.Lines {
		field, value, found := strings.Cut(line, ":")
		if !found {
			value = ""
		}
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "data":
			data = append(data, value)
		case "event":
			name = value
		}
	}
	var v object
	if json.Unmarshal([]byte(strings.Join(data, "\n")), &v) != nil {
		return nil, name
	}
	return v, name
}
func (e Event) WithData(v object) Event {
	lines := []string{}
	added := false
	for _, line := range e.Lines {
		field, _, _ := strings.Cut(line, ":")
		if field == "data" {
			if !added {
				lines = append(lines, "data: "+string(jsonx.Bytes(v)))
				added = true
			}
		} else {
			lines = append(lines, line)
		}
	}
	e.Lines = lines
	e.Raw = ""
	return e
}
func Read(r io.Reader, consume func(Event) error) error {
	reader := bufio.NewReader(r)
	lines := []string{}
	var raw strings.Builder
	lastEnding := ""
	size := 0
	for {
		line, err := reader.ReadString('\n')
		raw.WriteString(line)
		size += len(line)
		if size > 16<<20 {
			return errors.New("SSE event exceeds 16 MiB")
		}
		nl := "\n"
		if strings.HasSuffix(line, "\r\n") {
			nl = "\r\n"
		}
		text := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if text == "" && len(line) > 0 {
			ending := "\n"
			if strings.Contains(raw.String(), "\r\n") {
				ending = "\r\n"
			}
			if e := consume(Event{Lines: lines, Separator: nl, Raw: raw.String(), LineEnding: ending, Suffix: lastEnding + nl}); e != nil {
				return e
			}
			lines = nil
			size = 0
			raw.Reset()
			lastEnding = ""
		} else if len(line) > 0 {
			lines = append(lines, text)
			lastEnding = ""
			if strings.HasSuffix(line, "\n") {
				lastEnding = nl
			}
		}
		if err != nil {
			if len(lines) > 0 {
				ending := "\n"
				if strings.Contains(raw.String(), "\r\n") {
					ending = "\r\n"
				}
				if e := consume(Event{Lines: lines, Raw: raw.String(), LineEnding: ending, Suffix: lastEnding}); e != nil {
					return e
				}
			}
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

type object = map[string]any
