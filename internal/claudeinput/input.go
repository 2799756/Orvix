package claudeinput

import (
	"encoding/json"
	"io"
	"strings"
)

// Write 为常驻和临时 Claude Code 会话生成同一种用户消息。
func Write(w io.Writer, thread, prompt string, images []string) error {
	var content any = prompt
	if len(images) > 0 {
		blocks := make([]map[string]any, 0, len(images)+1)
		if prompt != "" {
			blocks = append(blocks, map[string]any{"type": "text", "text": prompt})
		}
		for _, url := range images {
			head, data, _ := strings.Cut(url, ",")
			mime := strings.TrimSuffix(strings.TrimPrefix(head, "data:"), ";base64")
			blocks = append(blocks, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": mime, "data": data}})
		}
		content = blocks
	}
	return json.NewEncoder(w).Encode(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}, "parent_tool_use_id": nil, "session_id": thread})
}
