package main

import (
	"encoding/xml"
	"os/exec"
	"strings"
)

// plistStringValue returns the string value stored under key in an XML
// property list, or "" when the key is absent or the data is not XML.
func plistStringValue(data []byte, key string) string {
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	wantValue := false
	for {
		token, err := decoder.Token()
		if err != nil {
			return ""
		}
		element, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		var text string
		switch element.Name.Local {
		case "key":
			if err := decoder.DecodeElement(&text, &element); err != nil {
				return ""
			}
			wantValue = strings.TrimSpace(text) == key
		case "string":
			if !wantValue {
				continue
			}
			if err := decoder.DecodeElement(&text, &element); err != nil {
				return ""
			}
			return text
		default:
			wantValue = false
		}
	}
}

// plistStringValueFromTool reads a key from any property list format through
// plutil, which is always present on macOS. It is the fallback for binary
// plists that plistStringValue cannot decode.
func plistStringValueFromTool(path, key string) string {
	out, err := exec.Command("/usr/bin/plutil", "-extract", key, "raw", "-o", "-", path).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
