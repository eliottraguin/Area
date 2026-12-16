package gmail

import "strings"

func newMail(params map[string]any) (outgoingMail, error) {
	to, _ := params["to"].(string)
	subject, _ := params["subject"].(string)
	if strings.TrimSpace(subject) == "" {
		return outgoingMail{}, invalidMail("Expected a non-empty email subject")
	}
	return outgoingMail{to: to, subject: subject}, nil
}
