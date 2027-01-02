package vm

// Where the VM's image keeps the VM's user, the o3s it installs for that user, and the proxy's CA that o3s receives.
const (
	// GuestHome is the VM's user's home folder.
	GuestHome = "/home/ubuntu"
	// GuestO3S is the o3s the VM's image installs for the VM's user, which the host runs inside the VM.
	GuestO3S = GuestHome + "/.local/bin/o3s"
	// GuestProxy is the folder the guest's o3s receives the proxy's CA certificate in, with the home.
	GuestProxy = GuestHome + "/.local/state/o3s/proxy"
	// TrustUnit is the image's unit that installs the received CA certificate into the system's trust store.
	TrustUnit = "o3s-trust.service"
	// EngineCA is the image's command that notes the trust bundle the engine starts with, the proxy's CA among its
	// roots, and tells whether it changed since.
	EngineCA = "o3s-engine-ca"
)

// GuestClockPort is the guest-side vsock port on which a VM takes the host's wall clock.
const GuestClockPort uint32 = 2416
