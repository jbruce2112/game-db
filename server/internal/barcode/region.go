package barcode

// Region is where a product with this code was probably sold, going by the
// country prefix of its number. Empty when that doesn't tell.
func Region(code string) string {
	if len(code) == 13 && code[0] == '0' {
		code = code[1:]
	}
	switch {
	case len(code) == 12:
		return "us"
	case len(code) != 13:
		return ""
	}
	switch prefix := code[:2]; {
	case prefix == "45" || prefix == "49":
		return "jp"
	case prefix == "93":
		return "au"
	case prefix >= "30" && prefix <= "44", prefix == "50", prefix == "54", prefix == "57",
		prefix == "64", prefix == "73", prefix >= "80" && prefix <= "84", prefix == "87":
		return "eu"
	}
	return ""
}
