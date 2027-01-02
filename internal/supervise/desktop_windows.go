package supervise

import (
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
// interactive token logon type. Session 0 holds services alone and counts as none.
func desktopSession(user string) (bool, error) {
	want, err := windows.StringToSid(user)
	// Hand back a user whose security identifier fails to read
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
		if sid, ok := sessionUser(s.SessionID); ok && sid.Equals(want) {
			return true, nil
		}
	}
	return false, nil
}

// sessionUser names the account signed in to a session by its security identifier, where the session tells it.
func sessionUser(session uint32) (*windows.SID, bool) {
	name, okName := sessionText(session, wtsUserName)
	domain, okDomain := sessionText(session, wtsDomainName)
	// Leave a session whose account stays untold
	if !okName || !okDomain || name == "" {
		return nil, false
	}
	sid, _, _, err := windows.LookupSID("", domain+`\`+name)
	return sid, err == nil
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
