package output

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/fatih/color"
)

type Printer struct {
	info    *color.Color
	success *color.Color
	errC    *color.Color
	bold    *color.Color
	dim     *color.Color
	cyan    *color.Color
}

func NewPrinter(noColor bool) *Printer {
	color.NoColor = noColor
	return &Printer{
		info:    color.New(color.FgCyan),
		success: color.New(color.FgGreen),
		errC:    color.New(color.FgRed),
		bold:    color.New(color.Bold),
		dim:     color.New(color.FgHiBlack),
		cyan:    color.New(color.FgCyan),
	}
}

func (p *Printer) Info(format string, args ...interface{}) {
	p.info.Fprintf(os.Stdout, format+"\n", args...)
}

func (p *Printer) Success(format string, args ...interface{}) {
	p.success.Fprintf(os.Stdout, format+"\n", args...)
}

func (p *Printer) Error(format string, args ...interface{}) {
	p.errC.Fprintf(os.Stderr, format+"\n", args...)
}

func (p *Printer) Bold(format string, args ...interface{}) {
	p.bold.Fprintf(os.Stdout, format+"\n", args...)
}

func (p *Printer) Dim(format string, args ...interface{}) {
	p.dim.Fprintf(os.Stdout, format+"\n", args...)
}

func (p *Printer) StreamChunk(text string) {
	p.cyan.Fprint(os.Stdout, text)
}

func (p *Printer) Table(headers []string, rows [][]string) {
	if len(rows) == 0 {
		p.Dim("(no results)")
		return
	}
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = len(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if i < len(widths) && len(cell) > widths[i] {
				widths[i] = len(cell)
			}
		}
	}
	// Header
	var hdr, sep []string
	for i, h := range headers {
		hdr = append(hdr, fmt.Sprintf("%-*s", widths[i], h))
		sep = append(sep, strings.Repeat("─", widths[i]))
	}
	p.bold.Println(strings.Join(hdr, "  "))
	p.dim.Println(strings.Join(sep, "  "))
	// Rows
	for _, row := range rows {
		var cells []string
		for i := range headers {
			val := ""
			if i < len(row) {
				val = row[i]
			}
			cells = append(cells, fmt.Sprintf("%-*s", widths[i], val))
		}
		fmt.Println(strings.Join(cells, "  "))
	}
}

func (p *Printer) JSON(v interface{}) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		p.Error("json marshal: %v", err)
		return
	}
	fmt.Println(string(data))
}
