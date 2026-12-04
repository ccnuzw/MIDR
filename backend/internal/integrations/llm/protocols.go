package llm

import (
	"encoding/json"
	"strings"

	"midr/backend/internal/domain"
)

type messagesInput struct {
	Model     string               `json:"model"`
	Messages  []domain.TextMessage `json:"messages"`
	MaxTokens int                  `json:"max_tokens"`
	System    string               `json:"system,omitempty"`
}

func protocolInput(adapter, model string, turns []domain.TextMessage, maxTokens int) (any, error) {
	switch adapter {
	case Anthropic:
		var system []string
		var conversation []domain.TextMessage
		for _, turn := range turns {
			if turn.Role != "system" {
				conversation = append(conversation, turn)
				continue
			}
			if len(conversation) != 0 {
				return nil, domain.ErrInvalidInput
			}
			system = append(system, turn.Content)
		}
		if len(conversation) == 0 {
			return nil, domain.ErrInvalidInput
		}
		return messagesInput{Model: model, Messages: conversation, MaxTokens: maxTokens, System: strings.Join(system, "\n\n")}, nil
	case Responses:
		return struct {
			Model     string               `json:"model"`
			Input     []domain.TextMessage `json:"input"`
			MaxTokens int                  `json:"max_output_tokens"`
			Store     bool                 `json:"store"`
		}{Model: model, Input: turns, MaxTokens: maxTokens, Store: false}, nil
	default:
		return messagesInput{Model: model, Messages: turns, MaxTokens: maxTokens}, nil
	}
}

type textBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func protocolResult(adapter string, data []byte) (domain.TextResult, error) {
	switch adapter {
	case Anthropic:
		return messagesResult(data)
	case Responses:
		return responsesResult(data)
	default:
		return chatResult(data)
	}
}

func messagesResult(data []byte) (domain.TextResult, error) {
	var payload struct {
		StopReason string      `json:"stop_reason"`
		Content    []textBlock `json:"content"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return domain.TextResult{}, domain.ErrUpstreamInvalidResponse
	}
	var finish string
	switch payload.StopReason {
	case "end_turn", "stop_sequence":
		finish = "stop"
	case "max_tokens":
		finish = "length"
	case "refusal":
		return domain.TextResult{}, domain.ErrUpstreamRejected
	}
	var text strings.Builder
	for _, block := range payload.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	return textResult(text.String(), finish)
}

func responsesResult(data []byte) (domain.TextResult, error) {
	var payload struct {
		Status            string `json:"status"`
		IncompleteDetails struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
		Output []struct {
			Type    string      `json:"type"`
			Role    string      `json:"role"`
			Content []textBlock `json:"content"`
		} `json:"output"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return domain.TextResult{}, domain.ErrUpstreamInvalidResponse
	}
	var finish string
	switch payload.Status {
	case "completed":
		finish = "stop"
	case "failed":
		return domain.TextResult{}, domain.ErrUpstreamRejected
	case "incomplete":
		switch payload.IncompleteDetails.Reason {
		case "max_output_tokens":
			finish = "length"
		case "content_filter":
			return domain.TextResult{}, domain.ErrUpstreamRejected
		}
	}
	var text strings.Builder
	for _, item := range payload.Output {
		if item.Type != "message" || item.Role != "assistant" {
			continue
		}
		for _, block := range item.Content {
			switch block.Type {
			case "output_text":
				text.WriteString(block.Text)
			case "refusal":
				return domain.TextResult{}, domain.ErrUpstreamRejected
			}
		}
	}
	return textResult(text.String(), finish)
}

func chatResult(data []byte) (domain.TextResult, error) {
	var payload struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.Unmarshal(data, &payload) != nil || len(payload.Choices) == 0 {
		return domain.TextResult{}, domain.ErrUpstreamInvalidResponse
	}
	choice := payload.Choices[0]
	return textResult(choice.Message.Content, choice.FinishReason)
}

func textResult(text, finish string) (domain.TextResult, error) {
	if strings.TrimSpace(text) == "" || finish == "" {
		return domain.TextResult{}, domain.ErrUpstreamInvalidResponse
	}
	return domain.TextResult{Text: text, FinishReason: finish}, nil
}
