package supervise

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The classes WTSQuerySessionInformationW answers, by their place in WTS_INFO_CLASS.
const (
	wtsUserName   = 5
	wtsDomainName = 7
)

// wtsQuerySessionInformation asks Remote Desktop Services for one fact of a session.
var wtsQuerySessionInformation = windows.NewLazySystemDLL("wtsapi32.dll").NewProc("WTSQuerySessionInformationW")

// desktopSession reports whether the user holds an interactive session on this machine, signed in to its desktop
// or to a remote desktop that stays connected or waits to be reconnected, where Task Scheduler runs a task of the
// interactive token logon type. Session 0 holds services alone and counts as none. The user's account is named once,
// from its own security identifier, and each session is matched by the account it names, so a session counts without
// a lookup of its own, and an account that stays unnamed leaves the check unread.
func desktopSession(user string) (bool, error) {
	sid, err := windows.StringToSid(user)
	// Hand back a user whose security identifier fails to read
	if err != nil {
		return false, err
	}
	name, domain, _, err := sid.LookupAccount("")
	// Hand back a user whose account stays unnamed
	if err != nil {
		return false, err
	}
	var sessions *windows.WTS_SESSION_INFO
	var count uint32
	// Hand back sessions that stay unread
	if err := windows.WTSEnumerateSessions(0, 0, 1, &sessions, &count); err != nil {
		return false, err
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(sessions)))
	// Look for a session of the user's own among the signed-in ones
	for _, s := range unsafe.Slice(sessions, count) {
		// Pass over the services' session and one nobody is signed in to
		if s.SessionID == 0 || (s.State != windows.WTSActive && s.State != windows.WTSDisconnected) {
			continue
		}
		// Take a session the user is signed in to
		if sessionOf(s.SessionID, name, domain) {
			return true, nil
		}
	}
	return false, nil
}

// sessionOf reports whether the account signed in to a session is the named one, as Windows compares account names,
// without regard to case.
func sessionOf(session uint32, name, domain string) bool {
	user, okName := sessionText(session, wtsUserName)
	userDomain, okDomain := sessionText(session, wtsDomainName)
	return okName && okDomain && user != "" && strings.EqualFold(user, name) && strings.EqualFold(userDomain, domain)
}

// sessionText asks for one text fact of a session.
func sessionText(session uint32, class uintptr) (string, bool) {
	var buf *uint16
	var size uint32
	ok, _, _ := wtsQuerySessionInformation.Call(0, uintptr(session), class, uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&size)))
	// Report a fact the session keeps to itself
	if ok == 0 || buf == nil {
		return "", false
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(buf)))
	return windows.UTF16PtrToString(buf), true
}
