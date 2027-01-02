// Package fixture holds the values o3s tests use for examples, one value for each part a fixture plays, so every
// test reads the same and a value changes in one place.
//
// Names and addresses come from the ranges reserved for examples and documentation, and an address the proxy keeps
// closed from the range it stands for. A test keeps a literal where that value is itself what it checks, such as the
// order of versions, a malformed address, or a real release the stack runs.
package fixture

import (
	"strconv"
	"time"
)

// Hosts the allowlist names.
const (
	// Host is the host a test allows.
	Host = "example.com"
	// Subdomain is a name below Host.
	Subdomain = "api.example.com"
	// OtherHost is a second host, apart from Host.
	OtherHost = "example.org"
	// OtherWildcard covers every name below OtherHost.
	OtherWildcard = "*.example.org"
	// ThirdHost is a third host, apart from the other two.
	ThirdHost = "example.net"
	// RefusedName is a name the allowlist refuses.
	RefusedName = "blocked.example"
	// AbsentName is a name every resolver lacks.
	AbsentName = "absent.example"
	// NewHost and NextHost are two hosts a test allows afresh, apart from every other.
	NewHost  = "new.example.net"
	NextHost = "next.example.net"
)

// What travels through the relay between the cage and the host.
const (
	// Message is what the cage sends to a service on the host.
	Message = "hello from the cage"
	// Reply is what a service on the host sends back.
	Reply = "hello from the host"
	// Refusal is the reason the proxy gives for a tunnel it turns away.
	Refusal = "the allowlist leaves the host out"
	// SocketDir is the folder where the host's services listen for the cage.
	SocketDir = "/run/o3s"
	// VsockSocket is the socket beside which the host listens for a VM's vsock ports.
	VsockSocket = "/run/o3s/vm.vsock"
)

// What a run leaves behind.
const (
	// Duration is how long a host stays open, as the user types it.
	Duration = "90m"
	// LogFile is where a step writes its whole log.
	LogFile = "/var/log/o3s/example.log"
)

// The terminal a test draws on.
const (
	// TerminalColumns is how many columns a usual terminal opens with.
	TerminalColumns = 80
	// TerminalRows is how many rows a usual terminal opens with.
	TerminalRows = 24
)

// Machines a home runs on.
const (
	// SSHHost is the name a client reaches the machine by over SSH.
	SSHHost = "remote.example"
	// SSHBanner is the line an SSH client opens with, a comment after its version.
	SSHBanner = "SSH-2.0-Example_1.0 example\r\n"
	// GuestUser is the user a VM signs a client in as.
	GuestUser = "dev"
	// CageUser is the user the cage's tools run as, as the stack names it.
	CageUser = "ubuntu"
)

// A home's VM and what it is made with.
const (
	// VMName is the name of the VM a test's home lives in, as o3s names a home's VM.
	VMName = "o3s-dev"
	// CageContainer is the container the stack in the VM runs the cage in, as Compose names it.
	CageContainer = "o3s-dev-cage-1"
	// VMCPUs is how many processors the VM sees.
	VMCPUs = 2
	// VMMemory is the size of the VM's memory, in bytes.
	VMMemory = 4294967296
	// VMDisk is the size of the VM's disk, in bytes.
	VMDisk = 17179869184
	// VMData is the size of the disk that holds the home's data, in bytes.
	VMData = 68719476736
	// VMFolder is the folder a Windows host keeps the VM's files in.
	VMFolder = `C:\Users\dev\AppData\Local\o3s\vm\o3s-dev`
	// OtherVMName and OtherVMFolder are a second VM and its folder, apart from the first.
	OtherVMName   = "o3s-other"
	OtherVMFolder = `C:\Users\guest\AppData\Local\o3s\vm\o3s-other`
	// UserSID is the security identifier of the Windows user the VM belongs to.
	UserSID = "S-1-5-21-1-2-3-1001"
	// WindowsBinary is the o3s binary a Windows user installed.
	WindowsBinary = `C:\Users\dev\AppData\Local\o3s\bin\o3s.exe`
	// Launcher is the windowless launcher a Windows user installed beside the o3s binary.
	Launcher = `C:\Users\dev\AppData\Local\o3s\bin\o3sw.exe`
	// WindowsStateDir is a Windows user's state folder, as XDG_STATE_HOME names it.
	WindowsStateDir = `C:\Users\dev\.local\state`
	// PublicKey is the public key the VM's user takes for SSH, a key of the right shape that holds example text in place
	// of key material.
	PublicKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGV4YW1wbGUtcHVibGljLWtleS1mb3ItYS10ZXN0LXZt dev@example.com"
)

// What a home sets for its cage.
const (
	// CageCPUs is how many processors a home sets for its cage.
	CageCPUs = 2
	// CageMemory is the memory a home sets for its cage, as the settings write it.
	CageMemory = "2GiB"
)

// What a home sets for its VM.
const (
	// VMSetCPUs is how many processors a home sets for its VM.
	VMSetCPUs = 4
	// VMSetMemory is the memory a home sets for its VM, as the settings write it.
	VMSetMemory = "8GiB"
)

// Addresses the allowlist names.
const (
	// Address is a single address.
	Address = "192.0.2.1"
	// AddressV6 is a single IPv6 address.
	AddressV6 = "2001:db8::1"
	// Range is a range of addresses.
	Range = "198.51.100.0/24"
	// InnerRange is a narrower range inside Range.
	InnerRange = "198.51.100.0/28"
	// RangeAddress is an address inside InnerRange, and so inside Range.
	RangeAddress = "198.51.100.7"
)

// Addresses and ranges the proxy keeps closed, each from the range it stands for.
const (
	// LoopbackAddress is a machine's own address, which no rule opens.
	LoopbackAddress = "127.0.0.1"
	// LoopbackRange is the range that holds LoopbackAddress.
	LoopbackRange = "127.0.0.0/8"
	// MetadataAddress is the cloud metadata server's address, which no rule opens.
	MetadataAddress = "169.254.169.254"
	// LinkLocalRange is the range that holds MetadataAddress.
	LinkLocalRange = "169.254.0.0/16"
	// StandInAddress is an address that stands in for a name, which no rule opens.
	StandInAddress = "198.18.0.1"
	// StandInRange is the range that holds StandInAddress.
	StandInRange = "198.18.0.0/15"
	// WiderThanStandIn is a range that holds StandInRange.
	WiderThanStandIn = "198.0.0.0/8"
	// WiderThanLoopback is a range that holds LoopbackRange and starts outside it.
	WiderThanLoopback = "64.0.0.0/2"
	// EveryAddress is the range that holds every IPv4 address.
	EveryAddress = "0.0.0.0/0"
	// ThisNetwork is the first range EveryAddress holds that no rule opens.
	ThisNetwork = "0.0.0.0/8"
	// PrivateAddress is an address on a private network.
	PrivateAddress = "10.0.0.5"
	// PrivateRange is a range inside PrivateNetwork that holds PrivateAddress.
	PrivateRange = "10.0.0.0/24"
	// PrivateNetwork is the private network that holds PrivateRange.
	PrivateNetwork = "10.0.0.0/8"
	// WiderThanPrivate is a range that holds PrivateNetwork.
	WiderThanPrivate = "8.0.0.0/5"
	// OtherPrivateAddress and ThirdPrivateAddress sit on the other two private networks.
	OtherPrivateAddress = "172.16.0.1"
	ThirdPrivateAddress = "192.168.1.1"
	// SharedAddress sits on the network carriers share between their customers.
	SharedAddress = "100.64.0.1"
	// WiderThanShared is a range that holds SharedAddress.
	WiderThanShared = "100.0.0.0/8"
	// UnspecifiedAddress stands for no address at all.
	UnspecifiedAddress = "0.0.0.0"
	// ProtocolAddress sits in the range kept for protocol assignments.
	ProtocolAddress = "192.0.0.8"
	// BroadcastAddress reaches every machine on the local network.
	BroadcastAddress = "255.255.255.255"
	// MulticastAddress reaches a group of machines.
	MulticastAddress = "224.0.0.1"
	// LoopbackAddressV6 is a machine's own IPv6 address.
	LoopbackAddressV6 = "::1"
	// LinkLocalAddressV6 sits on the IPv6 link alone.
	LinkLocalAddressV6 = "fe80::1"
	// UniqueLocalAddressV6 sits on a private IPv6 network.
	UniqueLocalAddressV6 = "fd00::1"
	// MetadataAddressV6 and OtherMetadataAddressV6 are the IPv6 addresses of two clouds' metadata servers.
	MetadataAddressV6      = "fd00:ec2::254"
	OtherMetadataAddressV6 = "fd20:ce::254"
	// MappedMetadataAddressV6 is MetadataAddress written as an IPv4-mapped IPv6 address.
	MappedMetadataAddressV6 = "::ffff:169.254.169.254"
	// UnspecifiedAddressV6 stands for no IPv6 address at all.
	UnspecifiedAddressV6 = "::"
	// MulticastAddressV6 reaches a group of IPv6 machines.
	MulticastAddressV6 = "ff02::1"
)

// Addresses on a network inside the cage.
const (
	// Gateway is the cage's own address on a network inside it.
	Gateway = "203.0.113.1"
	// Source is the address a container inside the cage asks from.
	Source = "203.0.113.2"
	// OtherSource is a second container's address, apart from Source.
	OtherSource = "203.0.113.3"
)

// The test servers a suite raises on the machine it runs on.
const (
	// ServerAddress is the address the test servers listen on, in a range the proxy keeps open.
	ServerAddress = "192.0.2.10"
	// EchoHost is a test server's name the allowlist holds with a secret.
	EchoHost = "echo.example"
	// MirrorHost is a test server's name the allowlist holds plain, apart from any secret.
	MirrorHost = "mirror.example"
	// ServerPort is the port the test servers listen on.
	ServerPort = 8443
)

// HeldName is a name the cage answers itself, ahead of the host's DNS.
const HeldName = "proxy.example"

// Ports a host opens.
const (
	// Port is the port a host opens by default.
	Port = 443
	// OtherPort is a second port.
	OtherPort = 22
	// BadPort lies past the last port there is.
	BadPort = 70000
)

// Secrets the proxy injects.
const (
	// Secret is a secret a host carries.
	Secret = "EXAMPLE_TOKEN"
	// OtherSecret is a second secret.
	OtherSecret = "OTHER_TOKEN"
	// NewSecret is a secret the home has yet to know.
	NewSecret = "NEW_TOKEN"
	// SecretValue is the value a secret holds.
	SecretValue = "s3cr3t"
	// TokenValue is a secret long enough to be told apart inside base64.
	TokenValue = "tok-0123456789abcdef0123456789abcdef"
	// ExchangedToken is a token a host hands back in exchange for a secret.
	ExchangedToken = "xtk-fedcba9876543210fedcba9876543210"
	// RefreshToken is a token a host hands back beside ExchangedToken, which buys further tokens.
	RefreshToken = "rtk-aaaabbbbccccddddaaaabbbbccccdddd"
	// MarkerKey is a home's key, from which each secret's marker derives.
	MarkerKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	// SecretMarker is the marker the cage sends in place of Secret under MarkerKey.
	SecretMarker = "o3s-e42fae2cc5b39d4586c0df15cb670f7225d838d86ab0c35526b8bb6bcc3b0b4c"
	// OtherSecretMarker is the marker the cage sends in place of OtherSecret under MarkerKey.
	OtherSecretMarker = "o3s-e7730b230d34de609efedf56755a7096528abc22dff5385ba64ad6c4cb73a7ba"
	// Pin is a host's key as a pin names it, the SHA-256 of its SubjectPublicKeyInfo in base64.
	Pin = "sha256/47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="
	// LoginProtocol is a protocol whose login a handler swaps a secret into.
	LoginProtocol = "login"
	// StandIn is a value in the shape of what the cage holds in place of a token a host handed back.
	StandIn = "o3s-00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	// SignedToken is a token in the shape of a signed JWT, whose claims a tool reads.
	SignedToken = "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJleGFtcGxlIiwiZXhwIjo0MTAyNDQ0ODAwfQ.c2lnbmF0dXJlLW9mLXRoZS1pc3N1ZXI"
	// SignedTokenParts is the header and the claims of SignedToken, which its stand-in keeps.
	SignedTokenParts = "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJleGFtcGxlIiwiZXhwIjo0MTAyNDQ0ODAwfQ."
	// PrefixedToken is a token whose kind its first segments name, which a tool checks with its length.
	PrefixedToken = "ex-tok01-Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_Ab3_"
	// TokenPrefix is the kind PrefixedToken's first segments name.
	TokenPrefix = "ex-tok01-"
	// RandomToken is a token whose first segment is random, with letters after its digits.
	RandomToken = "f47ac10b-Q2xZr8LmVt3NpKw7YdHs5JcBf"
	// LongSegmentToken is a token whose first segment runs longer than a kind's name.
	LongSegmentToken = "abcdefghijkl-0123456789abcdef0123456789abcdef"
	// Right and OtherRight are two rights a token holds, as its forge names them.
	Right      = "read"
	OtherRight = "write"
	// Permission is a permission an app's token holds at a level, Right or OtherRight.
	Permission = "contents"
	// RightsRead is the request whose answer names a token's rights in the header RightsHeader.
	RightsRead   = "https://example.com/user"
	RightsHeader = "X-Example-Rights"
	// SignIn is a sign-in whose tokens the proxy keeps on the host.
	SignIn = "EXAMPLE_SIGNIN"
	// VerifiedSignIn is a sign-in whose tool checks its tokens, so they pass through to the cage alone.
	VerifiedSignIn = "VERIFIED_SIGNIN"
	// TokenEndpoint is the address a sign-in's tokens come from.
	TokenEndpoint = "https://example.com/oauth/token"
	// RevokeEndpoint is the address a sign-in's tokens are revoked at.
	RevokeEndpoint = "https://example.com/oauth/revoke"
	// EndpointPath is the path of TokenEndpoint.
	EndpointPath = "/oauth/token"
	// KeyEndpoint is the address where a sign-in mints a long-lived key.
	KeyEndpoint = "https://example.com/api/keys"
	// KeyPath is the path of KeyEndpoint.
	KeyPath = "/api/keys"
	// TokenSettings is the page a forge lists a token's rights on.
	TokenSettings = "https://example.com/settings/tokens"
	// SecretPurpose is what a secret is for, as the home describes it to the user.
	SecretPurpose = "Reads the example repositories"
	// KeyField is the top-level field KeyEndpoint's answer hands the key back in.
	KeyField = "raw_key"
)

// The keys the cage's agent signs with, and where.
const (
	// Fingerprint is the SHA256 fingerprint of the key Key names.
	Fingerprint = "SHA256:ZXhhbXBsZWtleWZpbmdlcnByaW50ZXhhbXBsZWtleWY"
	// OtherFingerprint is the SHA256 fingerprint of a second key in the user's SSH agent.
	OtherFingerprint = "SHA256:b3RoZXJleGFtcGxla2V5ZmluZ2VycHJpbnRvdGhlcmU"
	// OtherKey is the name a second key is bound under.
	OtherKey = "deploy"
	// OtherSSHUser is a user apart from the one a key logs in as.
	OtherSSHUser = "admin"
	// UserDestination is a destination that names the user a key logs in as.
	UserDestination = "git@remote.example"
	// OtherSSHHost is a second host a key logs in to over SSH.
	OtherSSHHost = "other.remote.example"
	// SSHUser is the user a key logs in as.
	SSHUser = "git"
	// OtherNamespace is a signature namespace apart from the one commit signing signs in.
	OtherNamespace = "file"
)

// The rules a secret's binding carries.
const (
	// Method is a method a binding lets through.
	Method = "GET"
	// OtherMethod is a method outside Method's binding.
	OtherMethod = "POST"
	// PathGlob is a binding's path glob that reaches across segments.
	PathGlob = "/v4/**"
	// SegmentGlob is a binding's path glob that holds a wildcard within one segment.
	SegmentGlob = "/v4/*/records"
	// BrokenGlob is a path glob that holds ** beside other characters in one segment.
	BrokenGlob = "/v4/a**"
	// InsidePath is a path PathGlob and SegmentGlob both hold.
	InsidePath = "/v4/zones/records"
	// OutsidePath is a path outside PathGlob.
	OutsidePath = "/v3/zones"
	// TokenPath is the path of the endpoint where a host hands out tokens in exchange for its secret.
	TokenPath = "/token"
	// EmptySegmentPath is a path whose segment SegmentGlob's wildcard leaves empty.
	EmptySegmentPath = "/v4//records"
	// EncodedSlashPath is a path that hides a slash inside the segment SegmentGlob's wildcard takes.
	EncodedSlashPath = "/v4/zones%2Fone/records"
	// EncodedBackslashPath is a path that hides a backslash inside the segment SegmentGlob's wildcard takes.
	EncodedBackslashPath = "/v4/zones%5Cone/records"
	// HeaderName is the one header a binding swaps its secret in.
	HeaderName = "Authorization"
	// HeaderSite is the inject site that swaps a secret in HeaderName alone.
	HeaderSite = "header:Authorization"
	// OtherHeaderName is a header outside HeaderName's binding.
	OtherHeaderName = "X-Api-Key"
	// ThirdHeaderName is a third header a binding names.
	ThirdHeaderName = "X-Api-Token"
	// Helper is a credential helper a binding names.
	Helper = "git"
	// OtherHelper is a second credential helper.
	OtherHelper = "docker"
	// HelperUser is a name a helper answers beside the marker.
	HelperUser = "__token__"
	// UnknownHelper is a helper o3s lacks.
	UnknownHelper = "shell"
)

// What waits in the approval queue for the user's answer.
const (
	// ApprovalID is the ID the queue gives its first entry.
	ApprovalID = "1"
	// OtherApprovalID is the ID the queue gives its second entry.
	OtherApprovalID = "2"
	// ThirdApprovalID is the ID the queue gives its third entry.
	ThirdApprovalID = "3"
	// Key is a key in the user's SSH agent, by its comment.
	Key = "work"
	// Namespace is the signature namespace commit signing signs in.
	Namespace = "git"
	// Job is a host job the cage asks to run.
	Job = "apply-example"
	// PlanHash is the hash of the plan a job applies.
	PlanHash = "sha256:4444444444444444444444444444444444444444444444444444444444444444"
	// JobRunID names one run of a host job across its phases.
	JobRunID = "5555555555555555"
	// PullRef is the ref a remote serves the head of a pull request under.
	PullRef = "refs/pull/7/head"
	// MainRef is the ref a remote serves its main branch under.
	MainRef = "refs/heads/main"
)

// What a host job runs with.
const (
	// OtherJob is a second host job, which plans on a pull request.
	OtherJob = "plan-example"
	// InitStep is a job's step that readies the tool in the checkout.
	InitStep = "tool init"
	// JobDir is the folder of a job's checkout its steps run in.
	JobDir = "deploy"
	// PlanStep is a job's step that writes its plan to PlanFile, run in JobDir.
	PlanStep = "tool plan -out=example.plan"
	// ApplyStep is a job's step that applies exactly the plan in PlanFile, run in JobDir.
	ApplyStep = "tool apply example.plan"
	// EscapingPath is a path that climbs out of a job's checkout.
	EscapingPath = "../deploy/example.plan"
	// PlanFile is where a job's plan steps write the plan, relative to the checkout.
	PlanFile = "deploy/example.plan"
	// EncryptedState is a job's state, encrypted, which the job hands back to the cage, relative to the checkout.
	EncryptedState = "deploy/state.enc.json"
	// EmptyDir is a folder of a job's checkout that holds no files.
	EmptyDir = "empty"
	// JobProxy is the proxy a job's steps reach the network through, the bridge in its container.
	JobProxy = "http://127.0.0.1:3128"
	// JobTime is how long a job may run before its deadline stops it.
	JobTime = "10m"
	// JobCPUs is how many processors a job may use.
	JobCPUs = 2
	// JobMemory is how much memory a job may use.
	JobMemory = "1GiB"
	// JobPIDs is how many processes a job may hold at once.
	JobPIDs = 256
	// BundleBound is the most bytes of bundle a call takes.
	BundleBound = 1048576
	// AgeKey is a key on the host a job decrypts with, by its name.
	AgeKey = "example-age"
	// KeyKind is the kind of AgeKey.
	KeyKind = "age"
	// SecretsFile is an encrypted file a job's key decrypts, relative to the checkout.
	SecretsFile = "secrets/example.yaml"
	// JSONSecretsFile is an encrypted JSON file, relative to the checkout.
	JSONSecretsFile = "secrets/example.json"
	// DotenvSecretsFile is an encrypted file of env lines, relative to the checkout.
	DotenvSecretsFile = "secrets/example.env"
	// IniSecretsFile is a file in a format without a top-level key for a single value.
	IniSecretsFile = "secrets/example.ini"
	// SecretValueLines is a secret's value that spans two lines.
	SecretValueLines = "s3cr3t\nsecond line"
	// AgeIdentity is the private half of AgeKey, shortened from the length of a post-quantum one.
	AgeIdentity = "AGE-SECRET-KEY-PQ-1EXAMPLE"
	// AgeRecipient is the recipient files encrypt to for AgeKey, shortened from the length of a post-quantum one.
	AgeRecipient = "age1pq1exampleexampleexampleexampleexampleexampleexampleexample"
	// PlainName is a value a job receives in plain form.
	PlainName = "EXAMPLE_PASSPHRASE"
	// LockFile is a lock file in a job's checkout, which names the providers the job's tools fetch.
	LockFile = "deploy/tool.lock"
	// LockGlob matches every lock file of a checkout, at any depth.
	LockGlob = "**/*.lock"
	// Branch is the ref a repository's main line goes by.
	Branch = "refs/heads/main"
	// PullHead is the ref a pull request's head goes by on one forge.
	PullHead = "refs/pull/1/head"
	// MergeRequestHead is the ref a pull request's head goes by on another forge.
	MergeRequestHead = "refs/merge-requests/1/head"
	// Project is the project a job runs in, by its host, owner and name.
	Project = "example.com/example/app"
	// EscapingProject is a project whose path climbs out of its host's folder.
	EscapingProject = "example.com/../example/app"
	// ClonedProject is Project with the suffix of a clone's address.
	ClonedProject = "example.com/example/app.git"
	// ProjectOrigin is the origin of Project, which a job's source comes from.
	ProjectOrigin = "https://example.com/example/app"
)

// The providers a host job's lock files name.
const (
	// ProviderLockFile is a provider lock file of a job's checkout, relative to the checkout.
	ProviderLockFile = "deploy/.terraform.lock.hcl"
	// OtherProviderLockFile is a second provider lock file of the checkout, apart from ProviderLockFile.
	OtherProviderLockFile = "other/.terraform.lock.hcl"
	// ProviderNamespace is the namespace of a provider a lock file names.
	ProviderNamespace = "examplecorp"
	// ProviderType is the type of a provider a lock file names.
	ProviderType = "widget"
	// ProviderVersion is the version of the provider a lock file pins.
	ProviderVersion = "1.2.3"
	// OtherProviderVersion is a second version of the provider, apart from ProviderVersion.
	OtherProviderVersion = "1.3.0"
	// ProviderPlatform is the operating system and architecture a job's providers run on.
	ProviderPlatform = "linux_amd64"
)

// Stores and the features they offer.
const (
	// Store is a store the tests reach.
	Store = "registry.example.com/features"
	// AbsentStore is a store out of reach.
	AbsentStore = "registry.example.org/features"
	// NestedStore is a store on its registry's host, with a group above it.
	NestedStore = "registry.example.com/group/features"
	// ShortStore is a store named without its registry's host, which the default registry serves.
	ShortStore = "example/features"
	// LongStore is a store whose registry's host runs wider than a narrow terminal leaves a column.
	LongStore = "registry.with-a-rather-long-name.example.com/features"
	// Feature is a feature that needs hosts, a secret and options.
	Feature = "tool"
	// OtherFeature is a plain second feature.
	OtherFeature = "other"
	// ThirdFeature is a third feature, which shares an option with Feature.
	ThirdFeature = "go"
	// Capability is a Linux capability a feature adds to the cage.
	Capability = "SYS_PTRACE"
	// SecurityOption is a security option a feature sets on the cage.
	SecurityOption = "seccomp=unconfined"
	// VolumeMount is a volume a feature mounts into the cage, as docker's --mount takes it.
	VolumeMount = "type=volume,source=example-data,target=/var/lib/example"
)

// What a feature sets up in the cage beside its hosts.
const (
	// Variable is a variable a feature sets for every process in the cage.
	Variable = "EXAMPLE_HOME"
	// ManagedFile is the name a feature gives a file it places in the cage.
	ManagedFile = "settings.json"
	// ManagedTarget is the absolute path where ManagedFile lands.
	ManagedTarget = "/etc/example/settings.json"
	// ManagedContent is the file that holds ManagedFile's content, relative to the feature's folder.
	ManagedContent = "o3s/settings.json"
	// EscapingContent is a content file that climbs out of the feature's folder.
	EscapingContent = "../o3s/settings.json"
	// StateDirTarget is an absolute target that names the state dir, which moves with the home.
	StateDirTarget = "/srv/${stateDir}/settings.json"
)

// Real endpoints the end-to-end tests reach on the internet, as a home does.
const (
	// GitHost is the host a project's repositories are cloned from, over HTTPS and SSH.
	GitHost = "github.com"
	// ImageRegistry is the container registry the stack's images come from.
	ImageRegistry = "ghcr.io"
	// LayerHost is the host the registry hands image layers out from.
	LayerHost = "pkg-containers.githubusercontent.com"
	// PublicAddress is an address on the internet that answers HTTPS.
	PublicAddress = "1.1.1.1"
)

// The author a commit names.
const (
	CommitName  = "Example"
	CommitEmail = "user@example.com"
)

// Repositories a project clones.
const (
	// Repo is a repository named by its owner, on the default host.
	Repo = "example/app"
	// OtherRepo is a second repository, apart from Repo.
	OtherRepo = "example/other"
	// NestedRepo is a repository on its own host, with groups above it.
	NestedRepo = "example.com/group/sub/app"
	// HostedRepo is a repository named with its host, one the allowlist leaves out.
	HostedRepo = "git.example/example/app"
)

// Versions of o3s and of features.
const (
	// Version is the version running or installed now.
	Version = "1.0.0"
	// NewerVersion is the version an update moves to, a major above Version.
	NewerVersion = "2.0.0"
	// Candidate is the first release candidate of NewerVersion.
	Candidate = "2.0.0-rc.1"
	// NextCandidate is the release candidate after Candidate.
	NextCandidate = "2.0.0-rc.2"
	// FurtherCandidate is a release candidate beyond NewerVersion, which the candidates' channel alone takes.
	FurtherCandidate = "3.0.0-rc.1"
	// DevBuild is a build outside every release.
	DevBuild = "1.0.0-SNAPSHOT-abc1234"
	// Commit is a full commit ID other than the one a checkout holds.
	Commit = "0123456789abcdef0123456789abcdef01234567"
	// OtherCommit is a second full commit ID, apart from Commit.
	OtherCommit = "89abcdef0123456789abcdef0123456789abcdef"
	// CageDigest is the digest the cage image is pinned at.
	CageDigest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	// CageVersion is the version the cage image is pinned at, the moment of its commit.
	CageVersion = "2026.01.02.030405"
	// NewerCageDigest is the digest of the later build of the cage image.
	NewerCageDigest = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	// NewerCageVersion is a later build of the cage image.
	NewerCageVersion = "2026.02.03.040506"
	// BridgeDigest is the digest the bridge image is pinned at.
	BridgeDigest = "sha256:5555555555555555555555555555555555555555555555555555555555555555"
	// NewerBridgeDigest is the digest of the later build of the bridge image.
	NewerBridgeDigest = "sha256:6666666666666666666666666666666666666666666666666666666666666666"
	// StackDigest is the digest of a home's stack a cage was made from.
	StackDigest = "3333333333333333333333333333333333333333333333333333333333333333"
	// ImageSum is the checksum of the VM's base image a home's VM boots.
	ImageSum = "7777777777777777777777777777777777777777777777777777777777777777"
	// NewerImageSum is the checksum of a later base image of the VM.
	NewerImageSum = "8888888888888888888888888888888888888888888888888888888888888888"
	// LatestImageSum is the checksum of a base image of the VM later than NewerImageSum's.
	LatestImageSum = "9999999999999999999999999999999999999999999999999999999999999999"
	// Reason is what an urgent fix of the VM's image mends, as its mark names it.
	Reason = "a flaw in the kernel's network stack"
	// PackedImage stands for the bytes of a packed base image of the VM a registry serves.
	PackedImage = "packed base image"
)

// Tags a feature carries.
const (
	// Major is the tag of Version's major.
	Major = "1"
	// NewerMajor is the tag of NewerVersion's major.
	NewerMajor = "2"
	// MinorTag pins more than a major.
	MinorTag = "1.0"
	// FloatingTag follows every release.
	FloatingTag = "latest"
)

// Options a feature offers, one of each kind the feature spec knows.
const (
	// Toggle is an option that takes true or false.
	Toggle = "debug"
	// Choice is an option that takes one of a closed list of values.
	Choice = "mode"
	// ChoiceValue is the value Choice falls back to.
	ChoiceValue = "strict"
	// OtherChoiceValue is the other value Choice takes.
	OtherChoiceValue = "loose"
	// Free is an option that takes any text, with values it proposes.
	Free = "version"
	// Proposal is a value Free proposes beside FloatingTag.
	Proposal = "lts"
)

// What a store and an update say about the parts they offer.
const (
	// FeatureTitle is the name Feature shows by.
	FeatureTitle = "Tool"
	// FeatureAbout says what Feature does.
	FeatureAbout = "Installs the tool"
	// OtherFeatureAbout says what OtherFeature does.
	OtherFeatureAbout = "Another tool"
	// ToggleAbout says what Toggle does.
	ToggleAbout = "Log every step"
	// ChoiceAbout says what Choice does.
	ChoiceAbout = "How strict the tool is"
	// FreeAbout says what Free does.
	FreeAbout = "The version to install"
	// StackChange is what a newer stack changes.
	StackChange = "1 file, 2 images"
)

// Folders a test works in.
const (
	// Binary is the o3s binary a user installed.
	Binary = "/home/ubuntu/.local/bin/o3s"
	// UserHome is the user's home folder, as HOME names it.
	UserHome = "/home/ubuntu"
	// HomeDir is the folder a test's home lives in.
	HomeDir = "/home/ubuntu/o3s"
	// HomeName is the name a test gives a home of its own, apart from the default.
	HomeName = "dev"
	// OtherHomeName is the name of a second home a machine keeps beside the default.
	OtherHomeName = "lab"
	// StateDir is the user's state folder, as XDG_STATE_HOME names it.
	StateDir = "/home/ubuntu/.local/state"
)

// The machine a home starts on at boot.
const (
	// BootID names one boot of the machine, as the kernel names it.
	BootID = "8f2c1e64-3b7a-4d5e-9c0f-1a2b3c4d5e6f"
	// HostUser is the user who runs o3s on the host, as the system names the account.
	HostUser = "ubuntu"
)

// Moments, in UTC with whole seconds.
const (
	// NowText is the moment a test looks from, Go's own reference time, a neutral day.
	NowText = "2006-01-02T15:04:05Z"
	// InAnHourText is an hour after NowText.
	InAnHourText = "2006-01-02T16:04:05Z"
	// InTwoHoursText is two hours after NowText.
	InTwoHoursText = "2006-01-02T17:04:05Z"
	// LongAgoText lies before any moment a test runs at, for a test that looks from the real clock.
	LongAgoText = "2000-01-01T00:00:00Z"
	// FarAheadText lies after any moment a test runs at, as far ahead as the kernel's clock rules reach.
	FarAheadText = "2037-12-31T23:59:59Z"
	// RenewedText is the start of the day a token set on NowText's day ends on after TokenDays.
	RenewedText = "2006-04-02T00:00:00Z"
)

// TokenDays is how many days a token lasts, one of the lengths GitHub offers.
const TokenDays = 90

// The moments as times.
var (
	// Now is NowText as a time.
	Now = at(NowText)
	// InAnHour is InAnHourText as a time.
	InAnHour = at(InAnHourText)
	// InTwoHours is InTwoHoursText as a time.
	InTwoHours = at(InTwoHoursText)
	// LongAgo is LongAgoText as a time.
	LongAgo = at(LongAgoText)
	// FarAhead is FarAheadText as a time.
	FarAhead = at(FarAheadText)
)

// at reads a moment the set holds, every one of which reads.
func at(text string) time.Time {
	t, _ := time.Parse(time.RFC3339, text)
	return t
}

// Env hands every value to a test script by a name of its own, the way the script reads it.
func Env() map[string]string {
	return map[string]string{
		"HOST":                       Host,
		"SUBDOMAIN":                  Subdomain,
		"OTHER_HOST":                 OtherHost,
		"OTHER_WILDCARD":             OtherWildcard,
		"THIRD_HOST":                 ThirdHost,
		"REFUSED_NAME":               RefusedName,
		"ABSENT_NAME":                AbsentName,
		"NEW_HOST":                   NewHost,
		"NEXT_HOST":                  NextHost,
		"MESSAGE":                    Message,
		"REPLY":                      Reply,
		"REFUSAL":                    Refusal,
		"SOCKET_DIR":                 SocketDir,
		"VSOCK_SOCKET":               VsockSocket,
		"DURATION":                   Duration,
		"LOG_FILE":                   LogFile,
		"TERMINAL_COLUMNS":           strconv.Itoa(TerminalColumns),
		"TERMINAL_ROWS":              strconv.Itoa(TerminalRows),
		"SSH_HOST":                   SSHHost,
		"SSH_BANNER":                 SSHBanner,
		"GUEST_USER":                 GuestUser,
		"VM_NAME":                    VMName,
		"CAGE_CONTAINER":             CageContainer,
		"VM_CPUS":                    strconv.Itoa(VMCPUs),
		"VM_MEMORY":                  strconv.Itoa(VMMemory),
		"VM_DISK":                    strconv.Itoa(VMDisk),
		"VM_DATA":                    strconv.Itoa(VMData),
		"VM_FOLDER":                  VMFolder,
		"OTHER_VM_NAME":              OtherVMName,
		"OTHER_VM_FOLDER":            OtherVMFolder,
		"USER_SID":                   UserSID,
		"LAUNCHER":                   Launcher,
		"WINDOWS_BINARY":             WindowsBinary,
		"WINDOWS_STATE_DIR":          WindowsStateDir,
		"CAGE_CPUS":                  strconv.Itoa(CageCPUs),
		"CAGE_MEMORY":                CageMemory,
		"VM_SET_CPUS":                strconv.Itoa(VMSetCPUs),
		"VM_SET_MEMORY":              VMSetMemory,
		"PUBLIC_KEY":                 PublicKey,
		"ADDRESS":                    Address,
		"ADDRESS_V6":                 AddressV6,
		"RANGE":                      Range,
		"INNER_RANGE":                InnerRange,
		"RANGE_ADDRESS":              RangeAddress,
		"HELD_NAME":                  HeldName,
		"LOOPBACK_ADDRESS":           LoopbackAddress,
		"LOOPBACK_RANGE":             LoopbackRange,
		"METADATA_ADDRESS":           MetadataAddress,
		"LINK_LOCAL_RANGE":           LinkLocalRange,
		"STAND_IN_ADDRESS":           StandInAddress,
		"STAND_IN_RANGE":             StandInRange,
		"WIDER_THAN_STAND_IN":        WiderThanStandIn,
		"WIDER_THAN_LOOPBACK":        WiderThanLoopback,
		"EVERY_ADDRESS":              EveryAddress,
		"THIS_NETWORK":               ThisNetwork,
		"PRIVATE_ADDRESS":            PrivateAddress,
		"PRIVATE_RANGE":              PrivateRange,
		"PRIVATE_NETWORK":            PrivateNetwork,
		"WIDER_THAN_PRIVATE":         WiderThanPrivate,
		"GATEWAY":                    Gateway,
		"SOURCE":                     Source,
		"OTHER_SOURCE":               OtherSource,
		"SERVER_ADDRESS":             ServerAddress,
		"ECHO_HOST":                  EchoHost,
		"MIRROR_HOST":                MirrorHost,
		"SERVER_PORT":                strconv.Itoa(ServerPort),
		"PORT":                       strconv.Itoa(Port),
		"OTHER_PORT":                 strconv.Itoa(OtherPort),
		"BAD_PORT":                   strconv.Itoa(BadPort),
		"SECRET":                     Secret,
		"OTHER_SECRET":               OtherSecret,
		"NEW_SECRET":                 NewSecret,
		"SECRET_VALUE":               SecretValue,
		"TOKEN_VALUE":                TokenValue,
		"EXCHANGED_TOKEN":            ExchangedToken,
		"REFRESH_TOKEN":              RefreshToken,
		"MARKER_KEY":                 MarkerKey,
		"SECRET_MARKER":              SecretMarker,
		"OTHER_SECRET_MARKER":        OtherSecretMarker,
		"PIN":                        Pin,
		"LOGIN_PROTOCOL":             LoginProtocol,
		"FINGERPRINT":                Fingerprint,
		"OTHER_FINGERPRINT":          OtherFingerprint,
		"OTHER_KEY":                  OtherKey,
		"USER_DESTINATION":           UserDestination,
		"OTHER_SSH_USER":             OtherSSHUser,
		"OTHER_SSH_HOST":             OtherSSHHost,
		"SSH_USER":                   SSHUser,
		"OTHER_NAMESPACE":            OtherNamespace,
		"STAND_IN":                   StandIn,
		"SIGNED_TOKEN":               SignedToken,
		"PREFIXED_TOKEN":             PrefixedToken,
		"SIGN_IN":                    SignIn,
		"VERIFIED_SIGN_IN":           VerifiedSignIn,
		"TOKEN_ENDPOINT":             TokenEndpoint,
		"REVOKE_ENDPOINT":            RevokeEndpoint,
		"RIGHT":                      Right,
		"OTHER_RIGHT":                OtherRight,
		"PERMISSION":                 Permission,
		"RIGHTS_READ":                RightsRead,
		"RIGHTS_HEADER":              RightsHeader,
		"ENDPOINT_PATH":              EndpointPath,
		"KEY_ENDPOINT":               KeyEndpoint,
		"KEY_PATH":                   KeyPath,
		"TOKEN_SETTINGS":             TokenSettings,
		"SECRET_PURPOSE":             SecretPurpose,
		"KEY_FIELD":                  KeyField,
		"SIGNED_TOKEN_PARTS":         SignedTokenParts,
		"TOKEN_PREFIX":               TokenPrefix,
		"RANDOM_TOKEN":               RandomToken,
		"LONG_SEGMENT_TOKEN":         LongSegmentToken,
		"METHOD":                     Method,
		"OTHER_METHOD":               OtherMethod,
		"PATH_GLOB":                  PathGlob,
		"SEGMENT_GLOB":               SegmentGlob,
		"INSIDE_PATH":                InsidePath,
		"OUTSIDE_PATH":               OutsidePath,
		"TOKEN_PATH":                 TokenPath,
		"EMPTY_SEGMENT_PATH":         EmptySegmentPath,
		"ENCODED_SLASH_PATH":         EncodedSlashPath,
		"ENCODED_BACKSLASH_PATH":     EncodedBackslashPath,
		"HEADER_NAME":                HeaderName,
		"HEADER_SITE":                HeaderSite,
		"BROKEN_GLOB":                BrokenGlob,
		"OTHER_HEADER_NAME":          OtherHeaderName,
		"THIRD_HEADER_NAME":          ThirdHeaderName,
		"HELPER":                     Helper,
		"OTHER_HELPER":               OtherHelper,
		"UNKNOWN_HELPER":             UnknownHelper,
		"HELPER_USER":                HelperUser,
		"APPROVAL_ID":                ApprovalID,
		"OTHER_APPROVAL_ID":          OtherApprovalID,
		"THIRD_APPROVAL_ID":          ThirdApprovalID,
		"KEY":                        Key,
		"NAMESPACE":                  Namespace,
		"JOB":                        Job,
		"PLAN_HASH":                  PlanHash,
		"JOB_RUN_ID":                 JobRunID,
		"PULL_REF":                   PullRef,
		"MAIN_REF":                   MainRef,
		"OTHER_JOB":                  OtherJob,
		"INIT_STEP":                  InitStep,
		"PLAN_STEP":                  PlanStep,
		"APPLY_STEP":                 ApplyStep,
		"PLAN_FILE":                  PlanFile,
		"ESCAPING_PATH":              EscapingPath,
		"ENCRYPTED_STATE":            EncryptedState,
		"EMPTY_DIR":                  EmptyDir,
		"JOB_PROXY":                  JobProxy,
		"JOB_TIME":                   JobTime,
		"JOB_CPUS":                   strconv.Itoa(JobCPUs),
		"JOB_MEMORY":                 JobMemory,
		"JOB_PIDS":                   strconv.Itoa(JobPIDs),
		"BUNDLE_BOUND":               strconv.Itoa(BundleBound),
		"AGE_KEY":                    AgeKey,
		"KEY_KIND":                   KeyKind,
		"SECRETS_FILE":               SecretsFile,
		"JSON_SECRETS_FILE":          JSONSecretsFile,
		"DOTENV_SECRETS_FILE":        DotenvSecretsFile,
		"INI_SECRETS_FILE":           IniSecretsFile,
		"SECRET_VALUE_LINES":         SecretValueLines,
		"AGE_RECIPIENT":              AgeRecipient,
		"AGE_IDENTITY":               AgeIdentity,
		"PLAIN_NAME":                 PlainName,
		"JOB_DIR":                    JobDir,
		"LOCK_FILE":                  LockFile,
		"LOCK_GLOB":                  LockGlob,
		"BRANCH":                     Branch,
		"PROVIDER_LOCK_FILE":         ProviderLockFile,
		"OTHER_PROVIDER_LOCK_FILE":   OtherProviderLockFile,
		"PROVIDER_NAMESPACE":         ProviderNamespace,
		"PROVIDER_TYPE":              ProviderType,
		"PROVIDER_VERSION":           ProviderVersion,
		"OTHER_PROVIDER_VERSION":     OtherProviderVersion,
		"PROVIDER_PLATFORM":          ProviderPlatform,
		"PULL_HEAD":                  PullHead,
		"MERGE_REQUEST_HEAD":         MergeRequestHead,
		"PROJECT":                    Project,
		"PROJECT_ORIGIN":             ProjectOrigin,
		"ESCAPING_PROJECT":           EscapingProject,
		"CLONED_PROJECT":             ClonedProject,
		"STORE":                      Store,
		"ABSENT_STORE":               AbsentStore,
		"NESTED_STORE":               NestedStore,
		"SHORT_STORE":                ShortStore,
		"LONG_STORE":                 LongStore,
		"FEATURE":                    Feature,
		"OTHER_FEATURE":              OtherFeature,
		"THIRD_FEATURE":              ThirdFeature,
		"CAPABILITY":                 Capability,
		"SECURITY_OPTION":            SecurityOption,
		"VOLUME_MOUNT":               VolumeMount,
		"VARIABLE":                   Variable,
		"MANAGED_FILE":               ManagedFile,
		"MANAGED_TARGET":             ManagedTarget,
		"MANAGED_CONTENT":            ManagedContent,
		"ESCAPING_CONTENT":           EscapingContent,
		"STATE_DIR_TARGET":           StateDirTarget,
		"REPO":                       Repo,
		"OTHER_REPO":                 OtherRepo,
		"NESTED_REPO":                NestedRepo,
		"HOSTED_REPO":                HostedRepo,
		"VERSION":                    Version,
		"NEWER_VERSION":              NewerVersion,
		"CANDIDATE":                  Candidate,
		"NEXT_CANDIDATE":             NextCandidate,
		"FURTHER_CANDIDATE":          FurtherCandidate,
		"DEV_BUILD":                  DevBuild,
		"COMMIT":                     Commit,
		"OTHER_COMMIT":               OtherCommit,
		"CAGE_DIGEST":                CageDigest,
		"CAGE_VERSION":               CageVersion,
		"NEWER_CAGE_DIGEST":          NewerCageDigest,
		"BRIDGE_DIGEST":              BridgeDigest,
		"NEWER_BRIDGE_DIGEST":        NewerBridgeDigest,
		"NEWER_CAGE_VERSION":         NewerCageVersion,
		"STACK_DIGEST":               StackDigest,
		"IMAGE_SUM":                  ImageSum,
		"NEWER_IMAGE_SUM":            NewerImageSum,
		"LATEST_IMAGE_SUM":           LatestImageSum,
		"PACKED_IMAGE":               PackedImage,
		"REASON":                     Reason,
		"MAJOR":                      Major,
		"TOGGLE":                     Toggle,
		"CHOICE":                     Choice,
		"CHOICE_VALUE":               ChoiceValue,
		"OTHER_CHOICE_VALUE":         OtherChoiceValue,
		"FREE":                       Free,
		"PROPOSAL":                   Proposal,
		"FEATURE_TITLE":              FeatureTitle,
		"FEATURE_ABOUT":              FeatureAbout,
		"OTHER_FEATURE_ABOUT":        OtherFeatureAbout,
		"TOGGLE_ABOUT":               ToggleAbout,
		"CHOICE_ABOUT":               ChoiceAbout,
		"FREE_ABOUT":                 FreeAbout,
		"STACK_CHANGE":               StackChange,
		"BINARY":                     Binary,
		"BOOT_ID":                    BootID,
		"HOME_DIR":                   HomeDir,
		"HOME_NAME":                  HomeName,
		"HOST_USER":                  HostUser,
		"OTHER_HOME_NAME":            OtherHomeName,
		"STATE_DIR":                  StateDir,
		"USER_HOME":                  UserHome,
		"NEWER_MAJOR":                NewerMajor,
		"MINOR_TAG":                  MinorTag,
		"FLOATING_TAG":               FloatingTag,
		"NOW":                        NowText,
		"IN_AN_HOUR":                 InAnHourText,
		"IN_TWO_HOURS":               InTwoHoursText,
		"LONG_AGO":                   LongAgoText,
		"FAR_AHEAD":                  FarAheadText,
		"RENEWED":                    RenewedText,
		"TOKEN_DAYS":                 strconv.Itoa(TokenDays),
		"CAGE_USER":                  CageUser,
		"COMMIT_EMAIL":               CommitEmail,
		"COMMIT_NAME":                CommitName,
		"OTHER_PRIVATE_ADDRESS":      OtherPrivateAddress,
		"THIRD_PRIVATE_ADDRESS":      ThirdPrivateAddress,
		"SHARED_ADDRESS":             SharedAddress,
		"WIDER_THAN_SHARED":          WiderThanShared,
		"UNSPECIFIED_ADDRESS":        UnspecifiedAddress,
		"PROTOCOL_ADDRESS":           ProtocolAddress,
		"BROADCAST_ADDRESS":          BroadcastAddress,
		"MULTICAST_ADDRESS":          MulticastAddress,
		"LOOPBACK_ADDRESS_V6":        LoopbackAddressV6,
		"LINK_LOCAL_ADDRESS_V6":      LinkLocalAddressV6,
		"UNIQUE_LOCAL_ADDRESS_V6":    UniqueLocalAddressV6,
		"METADATA_ADDRESS_V6":        MetadataAddressV6,
		"OTHER_METADATA_ADDRESS_V6":  OtherMetadataAddressV6,
		"MAPPED_METADATA_ADDRESS_V6": MappedMetadataAddressV6,
		"UNSPECIFIED_ADDRESS_V6":     UnspecifiedAddressV6,
		"MULTICAST_ADDRESS_V6":       MulticastAddressV6,
		"GIT_HOST":                   GitHost,
		"IMAGE_REGISTRY":             ImageRegistry,
		"LAYER_HOST":                 LayerHost,
		"PUBLIC_ADDRESS":             PublicAddress,
	}
}
