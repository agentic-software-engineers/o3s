package stacktest

// A small public repository a cage clones over HTTPS through the host process.
const (
	// HelloWorld is the address the repository is cloned from.
	HelloWorld = "https://github.com/" + HelloWorldName
	// HelloWorldName is the repository as a home lists it.
	HelloWorldName = "octocat/Hello-World"
	// HelloWorldPath is the folder a cage keeps the clone in.
	HelloWorldPath = "/home/ubuntu/projects/github.com/" + HelloWorldName
)
