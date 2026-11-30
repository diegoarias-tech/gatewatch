package slack

type text struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Verbatim bool   `json:"verbatim,omitempty"`
}

type block struct {
	Type     string `json:"type"`
	Text     *text  `json:"text,omitempty"`
	Fields   []text `json:"fields,omitempty"`
	Elements []any  `json:"elements,omitempty"`
}

// attachment is one card; Fallback is what a push notification and the sidebar show, so no top-level text repeats it.
type attachment struct {
	Color    string  `json:"color"`
	Fallback string  `json:"fallback"`
	Blocks   []block `json:"blocks"`
}

type message struct {
	Channel     string       `json:"channel,omitempty"`
	TS          string       `json:"ts,omitempty"`
	Attachments []attachment `json:"attachments,omitempty"`
	UnfurlLinks bool         `json:"unfurl_links"`
	UnfurlMedia bool         `json:"unfurl_media"`
}

// card is a one-attachment message whose preview is fallback.
func card(color, fallback string, blocks ...block) message {
	if len(blocks) > maxBlocks {
		blocks = blocks[:maxBlocks]
	}
	return message{Attachments: []attachment{{Color: color, Fallback: truncate(fallback, maxPreview), Blocks: blocks}}}
}

// preview is the text a push notification and the sidebar show for m.
func (m message) preview() string {
	if len(m.Attachments) == 0 {
		return ""
	}
	return m.Attachments[0].Fallback
}

const (
	maxSection = 3000
	maxField   = 2000
	maxContext = 2000
	maxPreview = 300
	maxBlocks  = 50
)

func mrkdwn(s string, limit int) text {
	return text{Type: "mrkdwn", Text: truncate(s, limit), Verbatim: true}
}

func section(s string) block {
	t := mrkdwn(s, maxSection)
	return block{Type: "section", Text: &t}
}

func contextLine(s string) block {
	return block{Type: "context", Elements: []any{mrkdwn(s, maxContext)}}
}
