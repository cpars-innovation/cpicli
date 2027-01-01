package iflow

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Cell is one value of a row in a table setting, such as the headers of a
// content modifier.
type Cell struct {
	Column string `json:"column"`
	Value  string `json:"value"`
}

// TableRows reads the value of a table setting; ok is false when it is none.
func TableRows(value string) (rows [][]Cell, ok bool) {
	var t struct {
		Rows []struct {
			Cells []struct {
				ID   string `xml:"id,attr"`
				Text string `xml:",chardata"`
			} `xml:"cell"`
		} `xml:"row"`
	}
	if !strings.HasPrefix(strings.TrimSpace(value), "<row>") || xml.Unmarshal([]byte("<t>"+value+"</t>"), &t) != nil {
		return nil, false
	}
	for _, r := range t.Rows {
		row := []Cell{}
		for _, c := range r.Cells {
			row = append(row, Cell{c.ID, c.Text})
		}
		rows = append(rows, row)
	}
	return rows, true
}

// sameTable reports whether two values are tables with the same rows, in
// whatever way they are written. An empty cell is as good as none.
func sameTable(a, b string) bool {
	x, ok := TableRows(a)
	y, also := TableRows(b)
	return ok && also && slices.EqualFunc(x, y, func(x, y []Cell) bool {
		texts := func(row []Cell) map[string]string {
			out := map[string]string{}
			for _, c := range row {
				if c.Value != "" {
					out[c.Column] = c.Value
				}
			}
			return out
		}
		return maps.Equal(texts(x), texts(y))
	})
}

// tableValue writes rows, a JSON array of objects, as the value of a table
// setting with these columns. A column that is not given is empty.
func tableValue(rows string, columns []string) (string, error) {
	var in []map[string]string
	if err := json.Unmarshal([]byte(rows), &in); err != nil {
		return "", fmt.Errorf("a table needs all its rows as a JSON array of objects with texts, columns: %s", strings.Join(columns, ", "))
	}
	var w strings.Builder
	for _, r := range in {
		for k := range r {
			if !slices.Contains(columns, k) {
				return "", fmt.Errorf("the table has no column %q (columns: %s)", k, strings.Join(columns, ", "))
			}
		}
		w.WriteString("<row>")
		for _, c := range columns {
			fmt.Fprintf(&w, "<cell id='%s'>%s</cell>", escaped(c), escaped(r[c]))
		}
		w.WriteString("</row>")
	}
	return w.String(), nil
}

// TableValue is the new value of a table setting that has value now. rows is a
// JSON array of objects; known are the columns when the table is empty.
func TableValue(value, rows string, known []string) (string, error) {
	var columns []string
	now, _ := TableRows(value)
	for _, r := range now {
		for _, c := range r {
			if !slices.Contains(columns, c.Column) {
				columns = append(columns, c.Column)
			}
		}
	}
	if len(columns) == 0 {
		columns = known
	}
	return tableValue(rows, columns)
}
