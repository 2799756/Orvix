package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 第一页包含文本，第二页只画出 HELLO 轮廓，确保原生提取和 OCR 可在同一文件中工作。
func TestAttachmentWindowsPDF(t *testing.T) {
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	add := func(body string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offsets)-1, body)
	}
	add("<< /Type /Catalog /Pages 2 0 R >>")
	add("<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>")
	for _, n := range []int{6, 7} {
		add(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 400 180] /Resources << /Font << /F1 5 0 R >> >> /Contents %d 0 R >>", n))
	}
	add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for _, data := range []string{
		"BT /F1 24 Tf 40 90 Td (CODE 0A101E) Tj ET",
		"6 w 40 60 m 40 100 l 40 80 m 68 80 l 68 60 m 68 100 l S " +
			"110 100 m 82 100 l 82 60 l 110 60 l 82 80 m 108 80 l S " +
			"122 100 m 122 60 l 148 60 l 158 100 m 158 60 l 184 60 l S " +
			"208 100 m 186 100 186 60 208 60 c 230 60 230 100 208 100 c S",
	} {
		add(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(data), data))
	}
	start := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), start)
	root := t.TempDir()
	f, err := saveResource(root, "mixed.pdf", &out)
	if err != nil {
		t.Fatal(err)
	}
	s := attachmentSet{root: root, files: []uploadedFile{f}}
	t.Setenv("PATH", filepath.Join(os.Getenv("SystemRoot"), "System32"))
	result, err := s.read(t.Context(), []byte(`{"item":1}`))
	if err != nil && strings.Contains(err.Error(), "未安装中文或英文") {
		t.Skip(err)
	}
	if err != nil || !strings.Contains(result, "0A101E") || !strings.Contains(strings.ReplaceAll(result, " ", ""), "HELLO") {
		t.Fatalf("%q %v", result, err)
	}
}
