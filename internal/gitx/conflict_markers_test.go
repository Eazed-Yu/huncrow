package gitx

import (
	"slices"
	"testing"
)

func TestConflictMarkers(t *testing.T) {
	for _, tt := range []struct {
		name, text string
		want       []MarkerRegion
		hasMarkers bool
	}{
		{name: "two sections", text: "head\n<<<<<<< HEAD\na\nb\n=======\nc\n>>>>>>> topic\ntail\n", want: []MarkerRegion{
			{Start: 1, End: 7, OursStart: 2, OursEnd: 4, BaseStart: -1, BaseEnd: -1, TheirsStart: 5, TheirsEnd: 6},
		}, hasMarkers: true},
		{name: "diff3 CRLF and empty sections", text: "head\r\n<<<<<<< HEAD\r\n||||||| base\r\na\r\n=======\r\n>>>>>>> topic", want: []MarkerRegion{
			{Start: 1, End: 6, OursStart: 2, OursEnd: 2, BaseStart: 3, BaseEnd: 4, TheirsStart: 5, TheirsEnd: 5},
		}, hasMarkers: true},
		{name: "multiple regions and wider markers", text: "<<<<<<<< HEAD\na\n========\nb\n>>>>>>>> topic\n<<<<<<<\n=======\n>>>>>>>\n", want: []MarkerRegion{
			{Start: 0, End: 5, OursStart: 1, OursEnd: 2, BaseStart: -1, BaseEnd: -1, TheirsStart: 3, TheirsEnd: 4},
			{Start: 5, End: 8, OursStart: 6, OursEnd: 6, BaseStart: -1, BaseEnd: -1, TheirsStart: 7, TheirsEnd: 7},
		}, hasMarkers: true},
		{name: "nested", text: "<<<<<<< outer\na\n<<<<<<< inner\nb\n=======\nc\n>>>>>>> inner\n=======\nd\n>>>>>>> outer\n", want: []MarkerRegion{
			{Start: 0, End: 10, OursStart: 1, OursEnd: 7, BaseStart: -1, BaseEnd: -1, TheirsStart: 8, TheirsEnd: 9},
			{Start: 2, End: 7, OursStart: 3, OursEnd: 4, BaseStart: -1, BaseEnd: -1, TheirsStart: 5, TheirsEnd: 6},
		}, hasMarkers: true},
		{name: "complete inner with incomplete outer", text: "<<<<<<< outer\n<<<<<<< inner\n=======\n>>>>>>> inner\n", want: []MarkerRegion{
			{Start: 1, End: 4, OursStart: 2, OursEnd: 2, BaseStart: -1, BaseEnd: -1, TheirsStart: 3, TheirsEnd: 3},
		}, hasMarkers: true},
		{name: "incomplete", text: ">>>>>>> early\n<<<<<<< ours\na\n||||||| base\n=======\nb\n", hasMarkers: true},
		{name: "missing separator", text: "<<<<<<< ours\na\n>>>>>>> theirs\n", hasMarkers: true},
		{name: "mismatched widths", text: "<<<<<<<< ours\na\n=======\nb\n>>>>>>>> theirs\n", hasMarkers: true},
		{name: "lone base", text: "||||||| base\n", hasMarkers: true},
		{name: "ordinary text", text: "  <<<<<<< indented\n=======\n<<<<< short\n<<<<<<<operator\ninline >>>>>>>\n"},
		{name: "empty"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := []byte(tt.text)
			if got := ConflictMarkers(data); !slices.Equal(got, tt.want) {
				t.Fatalf("regions = %+v, want %+v", got, tt.want)
			}
			if got := hasConflictMarkers(data); got != tt.hasMarkers {
				t.Fatalf("hasConflictMarkers = %t, want %t", got, tt.hasMarkers)
			}
		})
	}
}
