package names

import "testing"

func TestMachine(t *testing.T) {
	for _, n := range []string{"DR0000_0012.wav", "DR0000_0012S12.wav", "Voice 0042.m4a", "STE-014.WAV", "New Recording 7.m4a", "New Recording.m4a", "REC00017.WAV", "20190603_142210.m4a", "2019-06-03 14.22.10.wav", "191012_0021.WAV", "Track 07.mp3", "untitled.wav", "audio(3).wav", "AUD-20160704-WA0002.opus", "msg_0009.amr", "TAPE14.aiff", "001.wav", "test2.wav", "D2F0B1B4-9C1E-4A55-8F0E-112233445566.m4a"} {
		if !Machine(n) {
			t.Errorf("%s is a machine's name", n)
		}
	}
	for _, n := range []string{"Grandma bear story.m4a", "KIIS aircheck 1987 side A.mp3", "side_b_FINAL.mp3", "Rain.wav", "Act two, take 5.wav", "Test pressing talk.wav", "Voices in the hall.wav", "1994-07-14 Bear story.wav", "Tape 3 side A.wav", "Track day at the oval.mp3"} {
		if Machine(n) {
			t.Errorf("%s was written by a person", n)
		}
	}
}

func TestClean(t *testing.T) {
	for in, want := range map[string]string{"What? 14:30 \"live\"": "What 14-30 'live'", "..hidden. ": "hidden", "CON": "CON_", "a/b\\c": "a-b-c", "???": "", "Zoë": "Zoë", "../../etc/passwd": "-..-etc-passwd"} {
		if g := Clean(in); g != want {
			t.Errorf("%q: %q, want %q", in, g, want)
		}
	}
}
