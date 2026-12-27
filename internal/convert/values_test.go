package convert

import "testing"

func TestParseInt(t *testing.T) {
	ok := map[string]int64{
		"1234": 1234, "1,234": 1234, "￥1,234": 1234, "¥1,234": 1234, "\\1,234": 1234, "1,234円": 1234,
		"△100": -100, "▲1,000": -1000, "(500)": -500, "-42": -42, "－42": -42, "+7": 7,
		"１２３": 123, " 12 ": 12, "　３　": 3, "100.0": 100, "0": 0,
	}
	for in, want := range ok {
		got, err := parseInt(in)
		if err != nil || got != want {
			t.Errorf("%q: got %d %v, want %d", in, got, err, want)
		}
	}
	bad := map[string]error{
		"要確認": errNotNumber, "12a": errNotNumber, ",100": errNotNumber, "100,": errNotNumber,
		"1.5": errDecimal, "99999999999999999999": errTooBig, "-": errNotNumber, "": errNotNumber,
	}
	for in, want := range bad {
		if _, err := parseInt(in); err != want {
			t.Errorf("%q: got %v, want %v", in, err, want)
		}
	}
}

func TestParseDate(t *testing.T) {
	ok := map[string]string{
		"2026/4/1": "2026-04-01", "2026-04-01": "2026-04-01", "2026.4.1": "2026-04-01",
		"2026年4月1日": "2026-04-01", "20260401": "2026-04-01", "２０２６／０４／０１": "2026-04-01",
		"令和8年4月1日": "2026-04-01", "R8.4.1": "2026-04-01", "令和元年5月1日": "2019-05-01",
		"平成31年4月30日": "2019-04-30", "2026/04/01 10:30": "2026-04-01", "2026-04-01T10:30:00": "2026-04-01",
		"46113": "2026-04-01", "2028/2/29": "2028-02-29",
	}
	for in, want := range ok {
		d, err := parseDate(in)
		if err != nil || formatDate(d, "yyyy-mm-dd") != want {
			t.Errorf("%q: got %v %v, want %s", in, d, err, want)
		}
	}
	bad := map[string]error{
		"2026/02/30": errBadDate, "2027/2/29": errBadDate, "2026/13/1": errBadDate,
		"4/1": errNotDate, "26/4/1": errNotDate, "あした": errNotDate, "12345": errNotDate, "2026/4": errNotDate,
	}
	for in, want := range bad {
		if _, err := parseDate(in); err != want {
			t.Errorf("%q: got %v, want %v", in, err, want)
		}
	}
}

func TestFormats(t *testing.T) {
	d, _ := parseDate("2026/4/1")
	for f, want := range map[string]string{"yyyy-mm-dd": "2026-04-01", "yyyy/mm/dd": "2026/04/01", "yyyymmdd": "20260401"} {
		if got := formatDate(d, f); got != want {
			t.Errorf("%s: %s", f, got)
		}
	}
	if normalizeCode(" ０００１２３ ") != "000123" {
		t.Error("code")
	}
	if normalizeText(" 食パン\r\n（1斤） ") != "食パン （1斤）" {
		t.Error("text")
	}
	for in, want := range map[string]string{"=1+1": "'=1+1", "@SUM": "'@SUM", "-1": "'-1", "普通": "普通", "": ""} {
		if got := formulaSafe(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestParseIntRejectsAmbiguous(t *testing.T) {
	for in, want := range map[string]error{
		"△-100": errTwoSigns, "--100": errTwoSigns, "-(100)": errTwoSigns, "△￥-1,000": errTwoSigns, "+-5": errTwoSigns,
		"12,34": errComma, "1,2,3": errComma, "1,,234": errComma, "1234,567": errComma, "1,23": errComma, "12,34.00": errComma,
	} {
		if v, err := parseInt(in); err != want {
			t.Errorf("%q: got %d %v, want %v", in, v, err, want)
		}
	}
	for in, want := range map[string]int64{
		"-￥1,234": -1234, "￥-1,234": -1234, "△￥1,234,567円": -1234567, "１，２３４": 1234, "1,234.00": 1234, "(1,234)": -1234, "12,345": 12345,
	} {
		if v, err := parseInt(in); err != nil || v != want {
			t.Errorf("%q: got %d %v, want %d", in, v, err, want)
		}
	}
}

func TestParseDateRejectsAmbiguous(t *testing.T) {
	for in, want := range map[string]error{
		"R60401": errNotDate, "R070401": errNotDate, "令和8": errNotDate, "令和0年4月1日": errBadDate, "R0.4.1": errBadDate,
		"令和100年4月1日": errBadDate, "70401": errAmbiguousDate, "41231": errAmbiguousDate,
	} {
		if d, err := parseDate(in); err != want {
			t.Errorf("%q: got %v %v, want %v", in, d, err, want)
		}
	}
	for in, want := range map[string]string{
		"R8-4-1": "2026-04-01", "H31/4/30": "2019-04-30", "Ｒ８．４．１": "2026-04-01", "R元.5.1": "2019-05-01", "42000": "2014-12-27", "49999": "2036-11-20",
	} {
		if d, err := parseDate(in); err != nil || formatDate(d, "yyyy-mm-dd") != want {
			t.Errorf("%q: got %v %v, want %s", in, d, err, want)
		}
	}
}
