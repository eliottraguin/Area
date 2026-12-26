package api

import (
	"bytes"
	"encoding/json"
)

// UnmarshalJSON preserves exact parameter numbers through the generated HTTP
// decoder, including workflow imports. Keep unknown-field rejection so that
// the workflow body middleware continues to report unknown node properties.
func (n *Node) UnmarshalJSON(data []byte) error {
	type node Node
	var decoded node
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	*n = Node(decoded)
	return nil
}
