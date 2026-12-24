package gmail

import (
	"context"
	"regexp"
	"strings"

	gmailapi "google.golang.org/api/gmail/v1"
)

// A Gmail resource ID is not the RFC Message-ID used by mail readers.
func responseMail(ctx context.Context, api *gmailapi.Service, id string) (outgoingMail, error) {
	if !messageID.MatchString(id) {
		return outgoingMail{}, invalidMail("Expected a Gmail message identifier")
	}
	source, err := api.Users.Messages.Get("me", id).Format("metadata").
		MetadataHeaders("From", "Reply-To", "Subject", "Message-ID", "References", "In-Reply-To").
		Context(ctx).Do()
	if err != nil {
		return outgoingMail{}, readFailure(err, "Could not read the original Gmail message")
	}
	if source == nil || source.Id != id || source.ThreadId == "" || source.Payload == nil {
		return outgoingMail{}, invalidMail("Gmail did not return the original conversation")
	}
	return replyHeaders(source)
}

// Accept one bracketed identifier per token. Never copy arbitrary header
// lines from a received message into a new message.
var rfcMessageID = regexp.MustCompile(`^<[^<>@[:space:][:cntrl:]]+@[^<>@[:space:][:cntrl:]]+>$`)

func replyHeaders(source *gmailapi.Message) (outgoingMail, error) {
	fields := make(map[string]string)
	for _, h := range source.Payload.Headers {
		if h == nil {
			continue
		}
		name := strings.ToLower(h.Name)
		if _, duplicate := fields[name]; duplicate {
			return outgoingMail{}, invalidMail("The original email has ambiguous reply headers")
		}
		fields[name] = h.Value
	}
	to, ok := fields["reply-to"]
	if !ok {
		to = fields["from"]
	}
	parent := strings.TrimSpace(fields["message-id"])
	if !rfcMessageID.MatchString(parent) || len(parent) > 985 {
		return outgoingMail{}, invalidMail("The original email has no usable Message-ID")
	}
	refs := strings.Fields(fields["references"])
	if len(refs) == 0 && rfcMessageID.MatchString(fields["in-reply-to"]) {
		refs = []string{fields["in-reply-to"]}
	}
	for _, ref := range refs {
		if len(ref) > 985 || !rfcMessageID.MatchString(ref) {
			return outgoingMail{}, invalidMail("The original email has invalid References")
		}
	}
	return outgoingMail{
		to: to, subject: header(source.Payload, "Subject"),
		threadID: source.ThreadId, inReplyTo: parent,
		references: append(refs, parent),
	}, nil
}
