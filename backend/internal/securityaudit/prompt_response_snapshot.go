package securityaudit

import "strings"

// StageResponse 是输出（响应）侧审核的阶段标识。
//
// 输入侧沿用 "http"（请求体）与 WebSocket 的 "first_turn"/"subsequent_turn"；
// 输出侧使用本阶段，把"审核对象"从请求体切换为上游响应体。
const StageResponse = "response"

// IsResponseStage 报告 stage 是否属于输出（响应）审核阶段。
func IsResponseStage(stage string) bool {
	return strings.EqualFold(strings.TrimSpace(stage), StageResponse)
}

// extractResponseSegments 按协议从上游**响应体**中提取生成的文本。
//
// 与 extractProtocolSegments（面向请求体）成对存在、不可互相替代：
// 请求体与响应体的 JSON 结构完全不同（chat 请求是 messages[]，而响应是
// choices[].message.content），因此在同一函数里按协议分派两个方向。
func extractResponseSegments(protocol string, document any) []promptSegment {
	root, _ := document.(map[string]any)
	protocol = strings.ToLower(strings.TrimSpace(protocol))
	switch protocol {
	case "openai_chat_completions", "openai_chat", "chat_completions":
		return assistantSegments(extractChatCompletionResponse(root))
	case "anthropic_messages", "claude_messages", "messages":
		return assistantSegments(extractAnthropicMessagesResponse(root))
	case "gemini", "gemini_generate_content":
		return assistantSegments(extractGeminiResponse(root))
	case "openai_responses", "responses", "responses_websocket":
		return assistantSegments(extractResponsesAPIResponse(root))
	default:
		// 协议未标注（或新增协议尚未在此登记）时依序尝试各形态；一旦提取到
		// 文本即返回，避免同一响应在多种形态间被重复计入。
		if texts := extractChatCompletionResponse(root); len(texts) > 0 {
			return assistantSegments(texts)
		}
		if texts := extractAnthropicMessagesResponse(root); len(texts) > 0 {
			return assistantSegments(texts)
		}
		if texts := extractGeminiResponse(root); len(texts) > 0 {
			return assistantSegments(texts)
		}
		return assistantSegments(extractResponsesAPIResponse(root))
	}
}

// extractChatCompletionResponse 提取 OpenAI Chat Completions（及兼容协议）响应。
//
// 同时覆盖：
//   - choices[].message.content（chat，字符串或多模态数组）
//   - choices[].message.reasoning_content（部分模型返回的思维链；若随响应下发给
//     客户端，则同样属于"传输内容"，必须一并送审）
//   - choices[].text（legacy completions）
func extractChatCompletionResponse(root map[string]any) []string {
	if root == nil {
		return nil
	}
	choices, _ := root["choices"].([]any)
	result := make([]string, 0, len(choices))
	for _, item := range choices {
		choice, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if message, ok := choice["message"].(map[string]any); ok {
			result = append(result, contentTexts(message["content"])...)
			if reasoning := stringValue(message["reasoning_content"]); reasoning != "" {
				result = append(result, reasoning)
			}
		}
		if text := stringValue(choice["text"]); text != "" {
			result = append(result, text)
		}
	}
	return result
}

// extractAnthropicMessagesResponse 提取 Anthropic Messages 响应（content[] 文本块）。
func extractAnthropicMessagesResponse(root map[string]any) []string {
	if root == nil {
		return nil
	}
	return contentTexts(root["content"])
}

// extractGeminiResponse 提取 Gemini generateContent 响应（candidates[].content.parts[].text）。
func extractGeminiResponse(root map[string]any) []string {
	if root == nil {
		return nil
	}
	candidates, _ := root["candidates"].([]any)
	result := make([]string, 0, len(candidates))
	for _, item := range candidates {
		candidate, ok := item.(map[string]any)
		if !ok {
			continue
		}
		content, _ := candidate["content"].(map[string]any)
		if content == nil {
			continue
		}
		parts, _ := content["parts"].([]any)
		for _, part := range parts {
			object, ok := part.(map[string]any)
			if !ok {
				continue
			}
			if text := stringValue(object["text"]); text != "" {
				result = append(result, text)
			}
		}
	}
	return result
}

// extractResponsesAPIResponse 提取 OpenAI Responses API 响应。
//
// 覆盖 output_text 便捷字段与 output[].content[]（type=output_text）主结构；
// 顺带兼容 output[].arguments 之外的 refusal 文本字段。
func extractResponsesAPIResponse(root map[string]any) []string {
	if root == nil {
		return nil
	}
	result := make([]string, 0, 4)
	if text := stringValue(root["output_text"]); text != "" {
		result = append(result, text)
	}
	outputs, _ := root["output"].([]any)
	for _, item := range outputs {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if contents, ok := entry["content"].([]any); ok {
			result = append(result, contentTexts(contents)...)
		}
		if refusal := stringValue(entry["refusal"]); refusal != "" {
			result = append(result, refusal)
		}
	}
	return result
}

// assistantSegments 把响应侧文本统一标记为 assistant 片段。
//
// 响应侧不存在"用户轮次"概念，因此提取结果不做 latest-user-first 重排；
// role 仅用于事件留痕与后续策略区分（例如未来对思维链单独降级处置）。
func assistantSegments(texts []string) []promptSegment {
	result := make([]promptSegment, 0, len(texts))
	for _, text := range texts {
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			continue
		}
		result = append(result, promptSegment{text: trimmed, role: "assistant"})
	}
	return result
}
