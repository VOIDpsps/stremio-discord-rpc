//go:build windows

package main

var procGetUserDefaultUILanguage = kernel32.NewProc("GetUserDefaultUILanguage")

// systemLanguage maps the Windows display language (LANGID) to a tag that
// resolveLang understands.
func systemLanguage() string {
	r, _, _ := procGetUserDefaultUILanguage.Call()
	switch uint16(r) & 0x3ff { // primary language
	case 0x16:
		return "pt-BR"
	case 0x09:
		return "en"
	case 0x0a:
		return "es"
	case 0x0c:
		return "fr"
	case 0x07:
		return "de"
	case 0x10:
		return "it"
	case 0x11:
		return "ja"
	}
	return "en"
}
