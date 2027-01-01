package fixtures

import (
	"bytes"
	academypkg "lifeos/backend/academy"
	academymodel "lifeos/backend/academy/model"
	"os"
	"testing"
)

func SampleCourse(t *testing.T) academymodel.LearnCourse {
	raw, e := os.ReadFile("../../../contracts/course/example.lifeos-course")
	if e != nil {
		t.Fatal(e)
	}
	bundle, e := academypkg.LearnUnpack(raw)
	if e != nil {
		t.Fatal(e)
	}
	if len(bundle.Course.Questions) != 7 {
		t.Fatal("missing questions")
	}
	for _, badData := range [][]byte{bytes.ReplaceAll(raw, []byte("course.json"), []byte("../file.txt")), bytes.Replace(raw, []byte("garden"), []byte("garage"), 1), raw[:len(raw)/2]} {
		if _, e = academypkg.LearnUnpack(badData); e == nil {
			t.Fatal("accepted invalid archive")
		}
	}
	return bundle.Course
}
