package slack

import (
	"slices"
	"strings"

	"github.com/google/uuid"
	slackapi "github.com/slack-go/slack"
)

// Slack posts with the member's identity. Mark the blocks in the write
// itself so even a lost receipt cannot turn an acknowledgement into a new
// event. No workflow identifiers or credentials leave AREA.
const notificationPrefix = "area_notification_"

func isNotification(block slackapi.Block) bool {
	id, marked := strings.CutPrefix(block.ID(), notificationPrefix)
	return marked && uuid.Validate(id) == nil
}

func notificationBlocks(message string) []slackapi.Block {
	// Slack limits a section to 3000 characters. Keep the complete fallback
	// text on the message for notifications and screen readers.
	var blocks []slackapi.Block
	for part := range slices.Chunk([]rune(message), 3000) {
		text := slackapi.NewTextBlockObject(slackapi.MarkdownType, string(part), false, false)
		id := slackapi.SectionBlockOptionBlockID(notificationPrefix + uuid.NewString())
		blocks = append(blocks, slackapi.NewSectionBlock(text, nil, nil, id))
	}
	return blocks
}
