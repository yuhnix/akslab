package fault

import "bytes"

// stripComments removes full-line YAML comments.
func stripComments(raw []byte) []byte {
	var out [][]byte
	for line := range bytes.Lines(raw) {
		if !bytes.HasPrefix(bytes.TrimSpace(line), []byte("#")) {
			out = append(out, line)
		}
	}
	return bytes.Join(out, nil)
}
