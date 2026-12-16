package mediautil

import (
	"context"
	"testing"

	"github.com/gotd/td/tg"
	"github.com/krau/SaveAny-Bot/database"
)

func TestFilenameForSanitizesOriginalName(t *testing.T) {
	t.Parallel()

	message := testDocumentMessage()
	if got := FilenameFor(context.Background(), &database.User{}, message); got != "file.txt" {
		t.Fatalf("FilenameFor() = %q, want file.txt", got)
	}
}

func TestBuildFilenameTemplateDataSanitizesOriginalName(t *testing.T) {
	t.Parallel()

	message := testDocumentMessage()
	data := BuildFilenameTemplateData(message)
	if got := data["origname"]; got != "file.txt" {
		t.Fatalf("origname = %q, want file.txt", got)
	}
}

func TestFileIDTemplate(t *testing.T) {
	t.Parallel()
	user := &database.User{FilenameStrategy: "template", FilenameTemplate: "{{.fileid}}_{{.origname}}"}
	msg := testDocumentMessage()
	doc := msg.Media.(*tg.MessageMediaDocument).Document.(*tg.Document)
	doc.ID = 8123456789012345678
	for _, id := range []int{1, 203} {
		msg.ID = id
		if got := FilenameFor(t.Context(), user, msg); got != "8123456789012345678_file.txt" {
			t.Fatalf("message %d: got %q", id, got)
		}
	}
	doc.ID++
	if got := FilenameFor(t.Context(), user, msg); got != "8123456789012345679_file.txt" {
		t.Fatalf("different document: got %q", got)
	}
	user.FilenameTemplate = "{{.msgid}}_{{.origname}}"
	if got := FilenameFor(t.Context(), user, msg); got != "203_file.txt" {
		t.Fatalf("existing template: got %q", got)
	}
}

func TestFileIDMediaTypes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		media tg.MessageMediaClass
		want string
	}{
		{&tg.MessageMediaPhoto{Photo: &tg.Photo{ID: 9382}}, "9382"},
		{&tg.MessageMediaPhoto{Photo: &tg.PhotoEmpty{}}, ""},
		{&tg.MessageMediaDocument{Document: &tg.DocumentEmpty{}}, ""},
		{&tg.MessageMediaEmpty{}, ""},
	} {
		data := BuildFilenameTemplateData(&tg.Message{ID: 3, Media: tc.media})
		if got, ok := data["fileid"]; !ok || got != tc.want {
			t.Errorf("%T fileid = %q, want %q", tc.media, got, tc.want)
		}
	}
}

func testDocumentMessage() *tg.Message {
	return &tg.Message{
		ID: 1,
		Media: &tg.MessageMediaDocument{
			Document: &tg.Document{
				ID: 1,
				Attributes: []tg.DocumentAttributeClass{
					&tg.DocumentAttributeFilename{FileName: `linked\file.txt`},
				},
			},
		},
	}
}
