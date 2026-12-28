package when

import "testing"

func TestSay(t *testing.T) {
	for in, want := range map[string][2]string{
		"summer 1994": {"1994-22", "1994"}, "Summer of 1994": {"1994-22", "1994"}, "about 1987": {"1987~", "1987"}, "circa 1987": {"1987~", "1987"}, "c. 1987": {"1987~", "1987"},
		"the 80s": {"198X", ""}, "1980s": {"198X", ""}, "late 80s": {"[1987..1989]", ""}, "the early 1990s": {"[1990..1993]", ""},
		"between 1984 and 1986": {"[1984..1986]", ""}, "1985 or 86": {"[1985,1986]", ""}, "14 July 2001": {"2001-07-14", "2001-07-14"}, "July 14, 2001": {"2001-07-14", "2001-07-14"},
		"7/14/2001": {"2001-07-14", "2001-07-14"}, "2001-07-14": {"2001-07-14", "2001-07-14"}, "July 2001": {"2001-07", "2001-07"}, "2001-07": {"2001-07", "2001-07"},
		"Christmas 1994": {"1994-12-25", "1994-12-25"}, "'94": {"1994", "1994"}, "spring '03": {"2003-21", "2003"}, "1994": {"1994", "1994"}, "Dec 3rd, 1999": {"1999-12-03", "1999-12-03"}, "": {"", ""},
	} {
		d, ok := Say(in)
		if !ok || d.EDTF != want[0] || d.Plain != want[1] {
			t.Errorf("%q: %+v %v, want %v", in, d, ok, want)
		}
	}
	for _, in := range []string{"at the lake", "30 February 2001", "last week", "12345"} {
		if d, ok := Say(in); ok {
			t.Errorf("%q was read as %+v", in, d)
		}
	}
}

func TestFind(t *testing.T) {
	for in, want := range map[string][2]string{
		"Grandma bear story, lake house, summer 1994": {"1994-22", "Grandma bear story, lake house"},
		"KIIS aircheck, 1987, side A":                 {"1987", "KIIS aircheck, side A"}, "Aircheck 1987": {"1987", "Aircheck"},
		"30s promo for the car dealer": {"", "30s promo for the car dealer"}, "Space 1999 theme": {"", "Space 1999 theme"}, "Room 2010, hotel piano": {"", "Room 2010, hotel piano"},
		"Blade Runner 2049": {"", "Blade Runner 2049"}, "1812 Overture at the park": {"", "1812 Overture at the park"}, "Songs of the 60s": {"196X", "Songs of"},
		"Take 5":                            {"", "Take 5"},
		"Christmas morning 1994, the train": {"1994-12-25", "the train"},
	} {
		d, rest := Find(in)
		if d.EDTF != want[0] || rest != want[1] {
			t.Errorf("%q: %q %q", in, d.EDTF, rest)
		}
	}
}

func TestInName(t *testing.T) {
	for in, want := range map[string]string{"20190603_142210.m4a": "2019-06-03", "2019-06-03 14.22.10.wav": "2019-06-03", "191012_0021.WAV": "2019-10-12", "AUD-20160704-0002.opus": "2016-07-04", "DR0000_0012.wav": "", "Voice 0042.m4a": "", "STE-014.WAV": ""} {
		if d, _ := InName(in); d.EDTF != want {
			t.Errorf("%q: %q", in, d.EDTF)
		}
	}
}
