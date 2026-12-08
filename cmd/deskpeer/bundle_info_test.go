package main

import "testing"

const sampleInfoPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleExecutable</key>
	<string>DeskPeer</string>
	<key>CFBundleIdentifier</key>
	<string>top.syngnat.deskpeer</string>
	<key>CFBundleName</key>
	<string>DeskPeer</string>
</dict>
</plist>
`

func TestPlistStringValue(t *testing.T) {
	tests := []struct {
		name string
		data string
		key  string
		want string
	}{
		{name: "present key", data: sampleInfoPlist, key: "CFBundleIdentifier", want: "top.syngnat.deskpeer"},
		{name: "other key", data: sampleInfoPlist, key: "CFBundleName", want: "DeskPeer"},
		{name: "missing key", data: sampleInfoPlist, key: "CFBundleVersion", want: ""},
		{name: "not a plist", data: "plain text", key: "CFBundleIdentifier", want: ""},
		{name: "empty", data: "", key: "CFBundleIdentifier", want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := plistStringValue([]byte(test.data), test.key); got != test.want {
				t.Fatalf("plistStringValue(%q) = %q, want %q", test.key, got, test.want)
			}
		})
	}
}
