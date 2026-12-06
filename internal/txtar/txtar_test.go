package txtar

import "testing"

func TestTxtarParse(t *testing.T) {
	a := Parse([]byte("comment\n-- a.txt --\nhello\n-- dir/b.md --\n- x\n- y\n"))
	if string(a.Comment) != "comment\n" || len(a.Files) != 2 {
		t.Fatalf("%+v", a)
	}
	if a.Files[0].Name != "a.txt" || string(a.Files[0].Data) != "hello\n" {
		t.Fatalf("%+v", a.Files[0])
	}
	if a.Files[1].Name != "dir/b.md" || string(a.Files[1].Data) != "- x\n- y\n" {
		t.Fatalf("%+v", a.Files[1])
	}
}
