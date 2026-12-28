#!/bin/bash
# Builds a made-up library to try SineShelf with, and to take the screenshots from.
# Every voice is synthesized and every recording is invented. Usage: tools/demo.sh DIR
set -e
S="$(cd "$(dirname "$0")/.." && pwd)/testdata/demo"; D=${1:?where to}; mkdir -p "$D"; cd "$D"
mkdir -p "Airchecks/Overnights" "Airchecks/Station IDs" "Family/Answering machine" "Family/Holidays" "Family/Interviews" "Field/Animals" "Field/Water" "Field/Weather" "Machines" "Songs/Rehearsals" "Songs/Voice memos"
mk() { # clip, times to repeat, target, file time, then ffmpeg options
  local c=$1 n=$2 t=$3 d=$4; shift 4
  ffmpeg -v error -nostdin -y -stream_loop "$n" -i "$S/$c.mp3" -map_metadata -1 "$@" "$t"; touch -d "$d" "$t"; }
W="-c:a pcm_s24le -ar 48000"; A="-c:a aac -b:a 96k"
mk boat 0 "DR0000_0012.wav" "2016-07-03 15:42" $W -ac 2
mk song 0 "Voice 0042.m4a" "2019-03-09 07:14" $A -metadata creation_time=2019-03-09T12:14:00Z
mk aircheck 3 "aircheck_2001_B.mp3" "2026-11-30 21:10" -b:a 128k
mk rain 6 "STE-014.WAV" "2021-03-02 22:05" $W -ac 2 -write_bext 1 -metadata originator="Field recorder" -metadata origination_date=2021-03-02 -metadata origination_time=22:05:00
mk recital 0 "New Recording 7.m4a" "2023-05-20 14:30" $A
mk answering 0 "Tape 3 side A.wav" "2026-11-30 21:11" $W -af "pan=stereo|c0=c0|c1=0*c0"
mk frogs 9 "REC00017.WAV" "2018-06-03 02:11" $W
mk coil 0 "20190603_142210.m4a" "2019-06-03 14:22" $A
mk traffic 0 "Airchecks/Overnights/Traffic and weather together.mp3" "2008-06-02 05:10" -metadata title="Traffic and weather together" -metadata date=2008-06-02 -metadata KEYWORDS="weather; ladder"
mk aircheck 9 "Airchecks/Overnights/Midnight mix, raining in the valley.mp3" "2001-08-19 23:52" -b:a 128k -metadata title="Midnight mix, raining in the valley" -metadata date=2001-08-19 -metadata KEYWORDS="trance" -metadata RATING=100
mk station 0 "Airchecks/Station IDs/Top of the hour.mp3" "2008-03-14 12:00" -metadata title="Top of the hour" -metadata date=2008-03-14
mk answering 0 "Family/Answering machine/The turkey warning.mp3" "2003-11-26 18:02" -metadata title="The turkey warning" -metadata date=2003-11-26 -metadata artist="Mom" -metadata KEYWORDS="cat; Thanksgiving"
mk train 0 "Family/Holidays/It's a train.flac" "1998-01-10 10:00" -metadata title="It's a train!" -metadata date=1994-12-25 -metadata DATE_EDTF=1994-12-25 -metadata artist="Sam; Dad" -metadata MEDIA="Camcorder tape" -metadata RATING=100
mk bakery 0 "Family/Interviews/Three in the morning.flac" "1999-05-02 10:00" -metadata title="Three in the morning" -metadata date=1987 -metadata DATE_EDTF="1987~" -metadata artist="Aunt Rose" -metadata LOCATION="The bakery" -metadata MEDIA="Cassette, side B" -metadata KEYWORDS="work; food"
mk frogs 40 "Field/Animals/Frogs behind the pond, 2 am.mp3" "2018-06-03 02:00" -metadata title="Frogs behind the pond, 2 am" -metadata date=2018-06-03 -metadata KEYWORDS="night"
mk owls 5 "Field/Animals/Owls, back porch.flac" "2020-10-30 23:12" -metadata title="Owls, back porch" -metadata date=2020-10-30 -metadata KEYWORDS="night" -metadata comment=$'0:05 the close one answers\n0:47 both at once'
mk creek 12 "Field/Water/Creek below the old mill.mp3" "2021-04-11 09:30" -metadata title="Creek below the old mill" -metadata date=2021-04-11
mk rain 28 "Field/Weather/Rain on the tin roof.mp3" "2021-03-02 21:20" -metadata title="Rain on the tin roof" -metadata date=2021-03-02 -metadata KEYWORDS="storm; thunder" -metadata comment=$'0:06 first thunder\n3:07 gutter overflows'
mk wind 8 "Field/Weather/Wind in the rigging.flac" "2017-09-02 16:40" -metadata title="Wind in the rigging" -metadata date=2017-09-02 -metadata LOCATION="Harbor"
mk coil 1 "Machines/Contactor, not a happy coil.flac" "2019-06-03 14:20" -metadata title="Contactor, not a happy coil" -metadata date=2019-06-03
mk sewing 3 "Machines/Sewing machine before the fix.mp3" "2019-01-20 19:00" -metadata title="Sewing machine before the fix" -metadata date=2019-01-20
mk rehearsal 4 "Songs/Rehearsals/Act two, take five.mp3" "2012-02-18 20:15" -metadata title="Act two, take five" -metadata date=2012-02-18 -metadata KEYWORDS="piano" -metadata RATING=100
mk recital 2 "Songs/Rehearsals/Ode to joy, one wrong note.mp3" "2023-05-20 14:00" -metadata title="Ode to Joy, one wrong note" -metadata date=2023-05-20 -metadata KEYWORDS="piano"
mk bridge 2 "Songs/Voice memos/Bridge, maybe.m4a" "2015-11-07 22:40" $A -metadata title="Bridge, maybe" -metadata date=2015-11-07
mk song 1 "Songs/Voice memos/Slower than the last one.mp3" "2015-11-08 08:05" -metadata title="Slower than the last one" -metadata date=2015-11-08
echo "Made $(find . -type f | wc -l) recordings in $D"
