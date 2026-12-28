package datax

import (
	"fmt"
	"slices"
	"strconv"
)

// CSVChange is one difference between two CSV files. Row is the value of
// the key column, or the number of the data row (the header not counted);
// it is empty for a column added or removed.
type CSVChange struct {
	Row, Column, Kind string
	Old, New          *string
}

// CompareCSV lists the differences between the rows of a and b. With a
// header (the first row of each) columns are matched by name, else by
// position. With key, rows are matched by the value in that column (it
// needs a header); else by position.
func CompareCSV(a, b [][]string, header bool, key string) ([]CSVChange, error) {
	var ha, hb []string
	if header {
		if len(a) > 0 {
			ha, a = a[0], a[1:]
		}
		if len(b) > 0 {
			hb, b = b[0], b[1:]
		}
	} else {
		ha, hb = numbered(a), numbered(b)
	}
	var out []CSVChange
	for _, c := range ha {
		if !slices.Contains(hb, c) {
			out = append(out, CSVChange{Column: c, Kind: "removed"})
		}
	}
	for _, c := range hb {
		if !slices.Contains(ha, c) {
			out = append(out, CSVChange{Column: c, Kind: "added"})
		}
	}
	var common [][2]int
	for i, c := range ha {
		if j := slices.Index(hb, c); j >= 0 {
			common = append(common, [2]int{i, j})
		}
	}
	diff := func(row string, ra, rb []string) {
		for _, p := range common {
			va, vb := ra[p[0]], rb[p[1]]
			if va != vb {
				out = append(out, CSVChange{Row: row, Column: ha[p[0]], Kind: "changed", Old: &va, New: &vb})
			}
		}
	}
	if key == "" {
		for i := range max(len(a), len(b)) {
			row := strconv.Itoa(i + 1)
			switch {
			case i >= len(b):
				out = append(out, CSVChange{Row: row, Kind: "removed"})
			case i >= len(a):
				out = append(out, CSVChange{Row: row, Kind: "added"})
			default:
				diff(row, a[i], b[i])
			}
		}
		return out, nil
	}
	ka, kb := slices.Index(ha, key), slices.Index(hb, key)
	if ka < 0 || kb < 0 {
		return nil, fmt.Errorf("%w: the key column %q is not in both files", ErrUnsupported, key)
	}
	index := func(rows [][]string, k int) (map[string]int, error) {
		m := make(map[string]int, len(rows))
		for i, r := range rows {
			if _, dup := m[r[k]]; dup {
				return nil, &RowError{Row: i + 2, Column: k + 1, Msg: fmt.Sprintf("the key %q appears twice in the column %q", r[k], key)}
			}
			m[r[k]] = i
		}
		return m, nil
	}
	ia, err := index(a, ka)
	if err != nil {
		return nil, err
	}
	ib, err := index(b, kb)
	if err != nil {
		return nil, err
	}
	for _, r := range a {
		j, ok := ib[r[ka]]
		if !ok {
			out = append(out, CSVChange{Row: r[ka], Kind: "removed"})
			continue
		}
		diff(r[ka], r, b[j])
	}
	for _, r := range b {
		if _, ok := ia[r[kb]]; !ok {
			out = append(out, CSVChange{Row: r[kb], Kind: "added"})
		}
	}
	return out, nil
}

// numbered names the columns of headerless rows 1, 2, 3...
func numbered(rows [][]string) []string {
	if len(rows) == 0 {
		return nil
	}
	n := make([]string, len(rows[0]))
	for i := range n {
		n[i] = strconv.Itoa(i + 1)
	}
	return n
}
