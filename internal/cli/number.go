package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/numx"
)

// The number commands: convert (bases and Roman numerals) and unit convert.

type numberConvertOut struct {
	ReadAs  string `json:"read_as"`
	Decimal string `json:"decimal"`
	Hex     string `json:"hex"`
	Octal   string `json:"octal"`
	Binary  string `json:"binary"`
	Roman   string `json:"roman,omitempty"`
}

func (d numberConvertOut) Text() string {
	s := fmt.Sprintf("decimal  %s\nhex      %s\noctal    %s\nbinary   %s\n", d.Decimal, d.Hex, d.Octal, d.Binary)
	if d.Roman != "" {
		s += "roman    " + d.Roman + "\n"
	}
	return s
}

func numberConvert() *cobra.Command {
	var base int
	cmd := &cobra.Command{
		Long: `Write a whole number in decimal, hexadecimal, octal and binary, and as a
Roman numeral when it is 1 to 3999.

The base of NUMBER follows from how it is written: 0x, 0o and 0b name
hexadecimal, octal and binary, digits alone are decimal, and letters are a
Roman numeral (MMXXVI, in either case, in its standard form). --base 2 to
36 reads NUMBER in that base instead (--base 16 reads ff). A sign may lead,
and "_" may group digits (1_000_000). A number may have up to 4096
characters; there is no other limit on its size. A NUMBER that cannot be
read is USAGE (exit 2). A negative NUMBER follows -- so it is not read as a
flag: toolips number convert -- -255.`,
		Example: `  toolips number convert 2026
  toolips number convert 0xff
  toolips number convert MCMXCIV
  toolips number convert zz --base 36`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := numx.Parse(args[0], base)
			if err != nil {
				return usageOf(err)
			}
			d := numberConvertOut{
				ReadAs:  readAs(n.Base),
				Decimal: n.Value.String(), Hex: numx.Text(n.Value, 16), Octal: numx.Text(n.Value, 8), Binary: numx.Text(n.Value, 2),
			}
			if n.Value.IsInt64() {
				if r, err := numx.ToRoman(int(n.Value.Int64())); err == nil {
					d.Roman = r
				}
			}
			return done(cmd, d)
		},
	}
	cmd.Flags().IntVar(&base, "base", 0, "read NUMBER in this base, 2 to 36; without it the way it is written says")
	return cmd
}

func readAs(base int) string {
	switch base {
	case 0:
		return "roman"
	case 2:
		return "binary"
	case 8:
		return "octal"
	case 10:
		return "decimal"
	case 16:
		return "hex"
	}
	return "base " + strconv.Itoa(base)
}

type unitValue struct {
	Unit  string  `json:"unit"`
	Value float64 `json:"value"`
	Text  string  `json:"text"`
}

type unitConvertOut struct {
	Value       float64     `json:"value"`
	Unit        string      `json:"unit"`
	Kind        string      `json:"kind"`
	Conversions []unitValue `json:"conversions"`
}

func (d unitConvertOut) Text() string {
	if len(d.Conversions) == 1 {
		c := d.Conversions[0]
		return c.Text + " " + c.Unit + "\n"
	}
	w := 0
	for _, c := range d.Conversions {
		w = max(w, len(c.Text))
	}
	var b strings.Builder
	for _, c := range d.Conversions {
		fmt.Fprintf(&b, "%*s %s\n", w, c.Text, c.Unit)
	}
	return b.String()
}

// unitTable lists the units of each kind for the help.
func unitTable() string {
	var b strings.Builder
	kind := ""
	for _, u := range numx.Units {
		if u.Kind != kind {
			if kind != "" {
				b.WriteString("\n")
			}
			kind = u.Kind
			fmt.Fprintf(&b, "  %-12s", kind)
		} else {
			b.WriteString(" ")
		}
		b.WriteString(u.Name)
	}
	return b.String() + "\n"
}

func numberUnitConvert() *cobra.Command {
	cmd := &cobra.Command{
		Long: `Convert a quantity, a number and its unit such as "5 km" or -40C, to UNIT,
or to every unit of its kind when UNIT is left out.

The units, by kind (the first of each is the base):

` + unitTable() + `
Names such as meter, mile, pound, liter, celsius also work. A unit is
matched as written first, then without regard to case when that names one
unit (kb is kB; mb and MB are megabytes, Mbit is megabits). A gallon, quart,
pint and cup are US liquid measures; kB, MB, GB are powers of 1000 and KiB,
MiB, GiB powers of 1024. The result has at most 12 significant digits. A
unit that is not known, units of two kinds, or a temperature below
absolute zero is USAGE (exit 2). A negative quantity follows -- so it is
not read as a flag: toolips number unit convert -- -40C F.`,
		Example: `  toolips number unit convert "5 km" mi
  toolips number unit convert 98.6F C
  toolips number unit convert "1.5 GiB"`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			v, from, err := numx.ParseQuantity(args[0])
			if err != nil {
				return usageOf(err)
			}
			targets := numx.KindUnits(from.Kind)
			if len(args) == 2 {
				to, err := numx.FindUnit(args[1])
				if err != nil {
					return usageOf(err)
				}
				targets = []numx.Unit{to}
			}
			d := unitConvertOut{Value: v, Unit: from.Name, Kind: from.Kind}
			for _, to := range targets {
				r, err := numx.Convert(v, from, to)
				if err != nil {
					return usageOf(err)
				}
				text := numx.FormatValue(r)
				f, _ := strconv.ParseFloat(text, 64)
				d.Conversions = append(d.Conversions, unitValue{Unit: to.Name, Value: f, Text: text})
			}
			return done(cmd, d)
		},
	}
	return cmd
}
