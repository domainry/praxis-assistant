package assistant

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
)

type memoryBlobStore struct {
	data map[string][]byte
}

func (m *memoryBlobStore) BackendName() string { return "memory" }
func (m *memoryBlobStore) PutObject(_ context.Context, key string, data []byte, _ string) error {
	cp := make([]byte, len(data))
	copy(cp, data)
	m.data[key] = cp
	return nil
}
func (m *memoryBlobStore) GetObject(_ context.Context, key string) ([]byte, error) {
	v, ok := m.data[key]
	if !ok {
		return nil, os.ErrNotExist
	}
	return v, nil
}
func (m *memoryBlobStore) ListObjects(_ context.Context, prefix string) ([]string, error) {
	var out []string
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	return out, nil
}
func (m *memoryBlobStore) DeletePrefix(_ context.Context, prefix string) error {
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			delete(m.data, k)
		}
	}
	return nil
}

func TestCondenseAttachmentForPromptKeepsRelevantMiddle(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("项目合同总览：本协议为东京企业版年度框架协议。\n")
	for i := 0; i < 120; i++ {
		sb.WriteString("这是一段常规通用免责条款和背景说明文字，用于模拟超长办公合同文档内容。\n")
	}
	sb.WriteString("核心报价条款：每席位价格底线为 120 美元，包含 99.9% SLA 保障与东京区域数据驻留。\n")
	for i := 0; i < 120; i++ {
		sb.WriteString("更多标准附录与签署流程说明，包含日常运维响应时间与工单升级路径。\n")
	}
	sb.WriteString("结语：双方代表签字后立即生效。")

	raw := sb.String()
	condensed, didCondense := condenseAttachmentForPrompt("价格底线和 SLA 是多少？", raw, 1200)
	if !didCondense {
		t.Fatalf("expected condensation for %d runes", len([]rune(raw)))
	}
	if len([]rune(condensed)) > 1400 {
		t.Fatalf("condensed output too large: %d runes", len([]rune(condensed)))
	}
	if !strings.Contains(condensed, "项目合同总览") {
		t.Fatalf("expected head section to be preserved")
	}
	if !strings.Contains(condensed, "120 美元") {
		t.Fatalf("expected question-relevant middle paragraph to be preserved")
	}
	if !strings.Contains(condensed, "立即生效") {
		t.Fatalf("expected tail section to be preserved")
	}
}

func TestExtractDocxText(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:r><w:t>第一段：Q1 报价确认</w:t></w:r></w:p>
    <w:p><w:r><w:t>第二段：周五前发送正式版</w:t></w:r></w:p>
  </w:body>
</w:document>`))
	_ = zw.Close()

	text, err := extractDocxText(buf.Bytes())
	if err != nil {
		t.Fatalf("extractDocxText failed: %v", err)
	}
	if !strings.Contains(text, "Q1 报价确认") || !strings.Contains(text, "周五前发送正式版") {
		t.Fatalf("unexpected docx text: %q", text)
	}
}

func TestExtractXlsxText(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	sw, _ := zw.Create("xl/sharedStrings.xml")
	_, _ = sw.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<sst><si><t>客户名称</t></si><si><t>Kenji Corp</t></si></sst>`))
	sh, _ := zw.Create("xl/worksheets/sheet1.xml")
	_, _ = sh.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<worksheet><sheetData>
  <row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1"><v>120</v></c></row>
  <row r="2"><c r="A2" t="s"><v>1</v></c><c r="B2"><v>99.9</v></c></row>
</sheetData></worksheet>`))
	_ = zw.Close()

	text, err := extractXlsxText(buf.Bytes())
	if err != nil {
		t.Fatalf("extractXlsxText failed: %v", err)
	}
	if !strings.Contains(text, "客户名称\t120") || !strings.Contains(text, "Kenji Corp\t99.9") {
		t.Fatalf("unexpected xlsx text: %q", text)
	}
}

func TestFullTextDocumentIndexAndSearchZeroTruncation(t *testing.T) {
	ctx := context.Background()
	store := newAssistantDocStore(&memoryBlobStore{data: map[string][]byte{}})
	var sb strings.Builder
	for page := 1; page <= 20; page++ {
		sb.WriteString("[Page ")
		sb.WriteString(string(rune('0'+page/10)) + string(rune('0'+page%10)))
		sb.WriteString("]\n")
		if page == 15 {
			sb.WriteString("特别违约金条款：若乙方未能在东京节点满足 99.95% 可用性，需返还当季 25% 服务费。\n")
		} else {
			for i := 0; i < 15; i++ {
				sb.WriteString("标准企业服务框架协议背景条款与常规运营说明文字，用于测试大文档完整建索引能力。\n")
			}
		}
	}
	resp, err := finalizeTextAttachment(ctx, store, "tenant_a", "user_a", parsedAttachmentResponse{
		Name: "tokyo-contract.pdf",
		Kind: "document",
	}, sb.String())
	if err != nil {
		t.Fatalf("finalizeTextAttachment failed: %v", err)
	}
	if !resp.Indexed || resp.DocumentID == "" || resp.ChunkCount < 5 {
		t.Fatalf("expected full-text indexed document, got %+v", resp)
	}
	if resp.Content != "" {
		t.Fatalf("large indexed document should not dump inline content into request payload")
	}

	matches, doc, err := store.searchDocument(ctx, "tenant_a", "user_a", resp.DocumentID, "违约金 25% 东京节点", 3)
	if err != nil {
		t.Fatalf("searchDocument failed: %v", err)
	}
	if doc.TotalChars < 5000 {
		t.Fatalf("expected full char count preserved, got %d", doc.TotalChars)
	}
	found := false
	for _, m := range matches {
		if strings.Contains(m.Text, "25% 服务费") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected Page 15 penalty clause to be retrieved without truncation, got %+v", matches)
	}

	// Cross-user isolation check: user_b in same tenant must NOT access user_a's document
	if _, _, err := store.searchDocument(ctx, "tenant_a", "user_b", resp.DocumentID, "违约金", 3); err == nil {
		t.Fatalf("expected cross-user access to be denied")
	}
	// Cross-tenant isolation check
	if _, _, err := store.searchDocument(ctx, "tenant_b", "user_a", resp.DocumentID, "违约金", 3); err == nil {
		t.Fatalf("expected cross-tenant access to be denied")
	}
	// Path traversal check
	if _, _, err := store.searchDocument(ctx, "tenant_a", "user_b", "../user_a/"+resp.DocumentID, "违约金", 3); err == nil {
		t.Fatalf("expected path traversal access to be denied")
	}
}
