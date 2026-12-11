package vm

// Where the VM's image keeps the VM's user and the o3s it installs for that user.
const (
	// GuestHome is the VM's user's home folder.
	GuestHome = "/home/ubuntu"
	// GuestO3S is the o3s the VM's image installs for the VM's user, which the host runs inside the VM.
	GuestO3S = GuestHome + "/.local/bin/o3s"
)
