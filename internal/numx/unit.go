package numx

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Unit is one unit of a kind of quantity. Factor is the size of one unit in
// the base unit of its kind (the first of the kind). Temperatures are the
// one kind with an offset: kelvin = (value + Offset) × Factor.
type Unit struct {
	Name    string   `json:"unit"`
	Kind    string   `json:"kind"`
	Factor  float64  `json:"-"`
	Offset  float64  `json:"-"`
	Aliases []string `json:"-"`
}

// Units are every unit, grouped by kind, the base unit first. The factors
// are exact by definition (the international yard and pound of 1959, the
// US liquid gallon, the IEC binary prefixes), except where a measured
// constant is named.
var Units = []Unit{
	{Name: "m", Kind: "length", Factor: 1, Aliases: []string{"meter", "meters", "metre", "metres"}},
	{Name: "km", Kind: "length", Factor: 1000, Aliases: []string{"kilometer", "kilometers", "kilometre", "kilometres"}},
	{Name: "cm", Kind: "length", Factor: 0.01, Aliases: []string{"centimeter", "centimeters", "centimetre", "centimetres"}},
	{Name: "mm", Kind: "length", Factor: 0.001, Aliases: []string{"millimeter", "millimeters", "millimetre", "millimetres"}},
	{Name: "um", Kind: "length", Factor: 1e-6, Aliases: []string{"µm", "micrometer", "micrometers", "micron"}},
	{Name: "nm", Kind: "length", Factor: 1e-9, Aliases: []string{"nanometer", "nanometers"}},
	{Name: "mi", Kind: "length", Factor: 1609.344, Aliases: []string{"mile", "miles"}},
	{Name: "yd", Kind: "length", Factor: 0.9144, Aliases: []string{"yard", "yards"}},
	{Name: "ft", Kind: "length", Factor: 0.3048, Aliases: []string{"foot", "feet"}},
	{Name: "in", Kind: "length", Factor: 0.0254, Aliases: []string{"inch", "inches"}},
	{Name: "nmi", Kind: "length", Factor: 1852, Aliases: []string{"nautical mile", "nautical miles"}},

	{Name: "kg", Kind: "mass", Factor: 1, Aliases: []string{"kilogram", "kilograms"}},
	{Name: "g", Kind: "mass", Factor: 0.001, Aliases: []string{"gram", "grams"}},
	{Name: "mg", Kind: "mass", Factor: 1e-6, Aliases: []string{"milligram", "milligrams"}},
	{Name: "t", Kind: "mass", Factor: 1000, Aliases: []string{"tonne", "tonnes", "metric ton"}},
	{Name: "lb", Kind: "mass", Factor: 0.45359237, Aliases: []string{"lbs", "pound", "pounds"}},
	{Name: "oz", Kind: "mass", Factor: 0.028349523125, Aliases: []string{"ounce", "ounces"}},
	{Name: "st", Kind: "mass", Factor: 6.35029318, Aliases: []string{"stone", "stones"}},

	{Name: "K", Kind: "temperature", Factor: 1, Aliases: []string{"kelvin"}},
	{Name: "C", Kind: "temperature", Factor: 1, Offset: 273.15, Aliases: []string{"°C", "degC", "celsius"}},
	{Name: "F", Kind: "temperature", Factor: 5.0 / 9, Offset: 459.67, Aliases: []string{"°F", "degF", "fahrenheit"}},

	{Name: "B", Kind: "data", Factor: 1, Aliases: []string{"byte", "bytes"}},
	{Name: "bit", Kind: "data", Factor: 0.125, Aliases: []string{"bits"}},
	{Name: "kB", Kind: "data", Factor: 1e3, Aliases: []string{"kilobyte", "kilobytes"}},
	{Name: "MB", Kind: "data", Factor: 1e6, Aliases: []string{"megabyte", "megabytes"}},
	{Name: "GB", Kind: "data", Factor: 1e9, Aliases: []string{"gigabyte", "gigabytes"}},
	{Name: "TB", Kind: "data", Factor: 1e12, Aliases: []string{"terabyte", "terabytes"}},
	{Name: "PB", Kind: "data", Factor: 1e15, Aliases: []string{"petabyte", "petabytes"}},
	{Name: "KiB", Kind: "data", Factor: 1 << 10, Aliases: []string{"kibibyte", "kibibytes"}},
	{Name: "MiB", Kind: "data", Factor: 1 << 20, Aliases: []string{"mebibyte", "mebibytes"}},
	{Name: "GiB", Kind: "data", Factor: 1 << 30, Aliases: []string{"gibibyte", "gibibytes"}},
	{Name: "TiB", Kind: "data", Factor: 1 << 40, Aliases: []string{"tebibyte", "tebibytes"}},
	{Name: "PiB", Kind: "data", Factor: 1 << 50, Aliases: []string{"pebibyte", "pebibytes"}},
	{Name: "kbit", Kind: "data", Factor: 125, Aliases: []string{"kilobit", "kilobits"}},
	{Name: "Mbit", Kind: "data", Factor: 125e3, Aliases: []string{"megabit", "megabits"}},
	{Name: "Gbit", Kind: "data", Factor: 125e6, Aliases: []string{"gigabit", "gigabits"}},

	{Name: "s", Kind: "time", Factor: 1, Aliases: []string{"sec", "second", "seconds"}},
	{Name: "ns", Kind: "time", Factor: 1e-9, Aliases: []string{"nanosecond", "nanoseconds"}},
	{Name: "us", Kind: "time", Factor: 1e-6, Aliases: []string{"µs", "microsecond", "microseconds"}},
	{Name: "ms", Kind: "time", Factor: 1e-3, Aliases: []string{"millisecond", "milliseconds"}},
	{Name: "min", Kind: "time", Factor: 60, Aliases: []string{"minute", "minutes"}},
	{Name: "h", Kind: "time", Factor: 3600, Aliases: []string{"hr", "hour", "hours"}},
	{Name: "d", Kind: "time", Factor: 86400, Aliases: []string{"day", "days"}},
	{Name: "wk", Kind: "time", Factor: 604800, Aliases: []string{"week", "weeks"}},

	{Name: "m2", Kind: "area", Factor: 1, Aliases: []string{"m²", "sq m"}},
	{Name: "km2", Kind: "area", Factor: 1e6, Aliases: []string{"km²", "sq km"}},
	{Name: "cm2", Kind: "area", Factor: 1e-4, Aliases: []string{"cm²"}},
	{Name: "mm2", Kind: "area", Factor: 1e-6, Aliases: []string{"mm²"}},
	{Name: "ha", Kind: "area", Factor: 1e4, Aliases: []string{"hectare", "hectares"}},
	{Name: "acre", Kind: "area", Factor: 4046.8564224, Aliases: []string{"acres", "ac"}},
	{Name: "ft2", Kind: "area", Factor: 0.09290304, Aliases: []string{"ft²", "sq ft"}},
	{Name: "in2", Kind: "area", Factor: 0.00064516, Aliases: []string{"in²", "sq in"}},
	{Name: "yd2", Kind: "area", Factor: 0.83612736, Aliases: []string{"yd²", "sq yd"}},
	{Name: "mi2", Kind: "area", Factor: 2589988.110336, Aliases: []string{"mi²", "sq mi"}},

	{Name: "m3", Kind: "volume", Factor: 1, Aliases: []string{"m³"}},
	{Name: "l", Kind: "volume", Factor: 1e-3, Aliases: []string{"L", "liter", "liters", "litre", "litres"}},
	{Name: "ml", Kind: "volume", Factor: 1e-6, Aliases: []string{"mL", "milliliter", "milliliters", "millilitre", "millilitres"}},
	{Name: "cl", Kind: "volume", Factor: 1e-5, Aliases: []string{"cL", "centiliter", "centilitre"}},
	{Name: "dl", Kind: "volume", Factor: 1e-4, Aliases: []string{"dL", "deciliter", "decilitre"}},
	{Name: "cm3", Kind: "volume", Factor: 1e-6, Aliases: []string{"cm³", "cc"}},
	{Name: "ft3", Kind: "volume", Factor: 0.028316846592, Aliases: []string{"ft³", "cu ft"}},
	{Name: "in3", Kind: "volume", Factor: 1.6387064e-5, Aliases: []string{"in³", "cu in"}},
	{Name: "gal", Kind: "volume", Factor: 3.785411784e-3, Aliases: []string{"gallon", "gallons"}},
	{Name: "qt", Kind: "volume", Factor: 9.46352946e-4, Aliases: []string{"quart", "quarts"}},
	{Name: "pt", Kind: "volume", Factor: 4.73176473e-4, Aliases: []string{"pint", "pints"}},
	{Name: "cup", Kind: "volume", Factor: 2.365882365e-4, Aliases: []string{"cups"}},
	{Name: "floz", Kind: "volume", Factor: 2.95735295625e-5, Aliases: []string{"fl oz", "fluid ounce", "fluid ounces"}},
	{Name: "tbsp", Kind: "volume", Factor: 1.478676478125e-5, Aliases: []string{"tablespoon", "tablespoons"}},
	{Name: "tsp", Kind: "volume", Factor: 4.92892159375e-6, Aliases: []string{"teaspoon", "teaspoons"}},

	{Name: "m/s", Kind: "speed", Factor: 1, Aliases: []string{"mps"}},
	{Name: "km/h", Kind: "speed", Factor: 1 / 3.6, Aliases: []string{"kph", "kmh"}},
	{Name: "mph", Kind: "speed", Factor: 0.44704, Aliases: []string{"mi/h"}},
	{Name: "kn", Kind: "speed", Factor: 1852.0 / 3600, Aliases: []string{"knot", "knots", "kt"}},
	{Name: "ft/s", Kind: "speed", Factor: 0.3048, Aliases: []string{"fps"}},

	{Name: "Pa", Kind: "pressure", Factor: 1, Aliases: []string{"pascal", "pascals"}},
	{Name: "hPa", Kind: "pressure", Factor: 100, Aliases: nil},
	{Name: "kPa", Kind: "pressure", Factor: 1e3, Aliases: nil},
	{Name: "MPa", Kind: "pressure", Factor: 1e6, Aliases: nil},
	{Name: "bar", Kind: "pressure", Factor: 1e5, Aliases: []string{"bars"}},
	{Name: "mbar", Kind: "pressure", Factor: 100, Aliases: nil},
	{Name: "psi", Kind: "pressure", Factor: 6894.757293168, Aliases: nil},
	{Name: "atm", Kind: "pressure", Factor: 101325, Aliases: nil},
	{Name: "mmHg", Kind: "pressure", Factor: 133.322387415, Aliases: nil},

	{Name: "J", Kind: "energy", Factor: 1, Aliases: []string{"joule", "joules"}},
	{Name: "kJ", Kind: "energy", Factor: 1e3, Aliases: []string{"kilojoule", "kilojoules"}},
	{Name: "MJ", Kind: "energy", Factor: 1e6, Aliases: []string{"megajoule", "megajoules"}},
	{Name: "cal", Kind: "energy", Factor: 4.184, Aliases: []string{"calorie", "calories"}},
	{Name: "kcal", Kind: "energy", Factor: 4184, Aliases: []string{"kilocalorie", "kilocalories"}},
	{Name: "Wh", Kind: "energy", Factor: 3600, Aliases: nil},
	{Name: "kWh", Kind: "energy", Factor: 3.6e6, Aliases: nil},
	{Name: "eV", Kind: "energy", Factor: 1.602176634e-19, Aliases: nil},
	{Name: "BTU", Kind: "energy", Factor: 1055.05585262, Aliases: []string{"btu"}},

	{Name: "W", Kind: "power", Factor: 1, Aliases: []string{"watt", "watts"}},
	{Name: "kW", Kind: "power", Factor: 1e3, Aliases: []string{"kilowatt", "kilowatts"}},
	{Name: "MW", Kind: "power", Factor: 1e6, Aliases: []string{"megawatt", "megawatts"}},
	{Name: "hp", Kind: "power", Factor: 745.69987158227022, Aliases: []string{"horsepower"}},
}

// FindUnit looks a unit up by its name or an alias: first as written, then
// ignoring case when that names one unit only.
func FindUnit(name string) (Unit, error) {
	name = strings.TrimSpace(name)
	var folded []Unit
	for _, u := range Units {
		for _, n := range append([]string{u.Name}, u.Aliases...) {
			if n == name {
				return u, nil
			}
			if strings.EqualFold(n, name) && (len(folded) == 0 || folded[len(folded)-1].Name != u.Name) {
				folded = append(folded, u)
			}
		}
	}
	if len(folded) == 1 {
		return folded[0], nil
	}
	if len(folded) > 1 {
		return Unit{}, invalid("%q could be %s or %s: write it with its exact case", name, folded[0].Name, folded[1].Name)
	}
	return Unit{}, invalid("unknown unit %q: run `toolips number unit convert --help` for the list", name)
}

// KindUnits are the units of one kind, the base unit first.
func KindUnits(kind string) []Unit {
	var us []Unit
	for _, u := range Units {
		if u.Kind == kind {
			us = append(us, u)
		}
	}
	return us
}

var quantity = regexp.MustCompile(`^\s*([+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d{1,3})?)\s*(\S.*?)\s*$`)

// ParseQuantity reads a value and its unit, such as "5 km", "-40°C" or
// "1.5e3 m".
func ParseQuantity(s string) (float64, Unit, error) {
	if len(s) > 256 {
		return 0, Unit{}, invalid("the quantity is longer than 256 characters")
	}
	m := quantity.FindStringSubmatch(s)
	if m == nil {
		return 0, Unit{}, invalid("cannot read %q: write a number and a unit, such as \"5 km\"", s)
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil || math.IsInf(v, 0) {
		return 0, Unit{}, invalid("the number %s is out of range", m[1])
	}
	u, err := FindUnit(m[2])
	if err != nil {
		return 0, Unit{}, err
	}
	return v, u, nil
}

// Convert turns v in unit from into unit to. Both must be of one kind. A
// temperature below absolute zero is refused.
func Convert(v float64, from, to Unit) (float64, error) {
	if from.Kind != to.Kind {
		return 0, invalid("cannot convert %s (%s) to %s (%s)", from.Name, from.Kind, to.Name, to.Kind)
	}
	base := (v + from.Offset) * from.Factor
	if from.Kind == "temperature" && base < 0 {
		return 0, invalid("%s %s is below absolute zero", FormatValue(v), from.Name)
	}
	r := base/to.Factor - to.Offset
	if math.IsInf(r, 0) || math.IsNaN(r) {
		return 0, invalid("the result is out of range")
	}
	return r, nil
}

// FormatValue writes v with at most 12 significant digits: plain digits
// from 1e-6 to 1e15, an exponent outside.
func FormatValue(v float64) string {
	r, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 12, 64), 64)
	if r == 0 {
		return "0"
	}
	if a := math.Abs(r); a >= 1e-6 && a < 1e15 {
		return strconv.FormatFloat(r, 'f', -1, 64)
	}
	return strconv.FormatFloat(r, 'g', -1, 64)
}
