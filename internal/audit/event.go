// Package audit records every decision the host takes about the cage's traffic as one OCSF event, built once in this
// package, which the host's log shows as a short line and the home's audit file holds whole.
package audit

// Version is the OCSF version every event follows.
const Version = "1.10.0"

// The categories, classes and activities of the events o3s records.
const (
	categorySystem      = 1
	categoryIAM         = 3
	categoryNetwork     = 4
	categoryApplication = 6

	classProcess      = 1007
	classAuthenticate = 3002
	classAuthorize    = 3003
	classNetwork      = 4001
	classHTTP         = 4002
	classDNS          = 4003
	classLifecycle    = 6002

	activityAssign    = 1
	activityLaunch    = 1
	activityLogon     = 1
	activityTerminate = 2
	activityOpen      = 1
	activityFail      = 4
	activityRefuse    = 5
	activityQuery     = 1
	activityStart     = 3
	activityStop      = 4
	activityEnable    = 6
	activityDisable   = 7
	activityOther     = 99
)

// The verdicts, severities and codes the events carry.
const (
	actionAllowed       = 1
	actionDenied        = 2
	dispositionAllowed  = 1
	dispositionBlocked  = 2
	severityInformation = 1
	severityLow         = 2
	directionOutbound   = 2
	rcodeNXDomain       = 3
	statusSuccess       = 1
	statusFailure       = 2
	authProtocolOther   = 99
)

// The profiles an event declares beyond its class.
const (
	profileNetworkProxy    = "network_proxy"
	profileSecurityControl = "security_control"
)

// Event is one OCSF event with exactly the attributes o3s fills.
type Event struct {
	ActivityID     int         `json:"activity_id"`
	ActivityName   string      `json:"activity_name,omitempty"`
	CategoryUID    int         `json:"category_uid"`
	ClassUID       int         `json:"class_uid"`
	TypeUID        int         `json:"type_uid"`
	Time           int64       `json:"time"`
	SeverityID     int         `json:"severity_id"`
	StatusDetail   string      `json:"status_detail,omitempty"`
	Metadata       Metadata    `json:"metadata"`
	ActionID       int         `json:"action_id,omitempty"`
	DispositionID  int         `json:"disposition_id,omitempty"`
	FirewallRule   *Rule       `json:"firewall_rule,omitempty"`
	SrcEndpoint    *Endpoint   `json:"src_endpoint,omitempty"`
	DstEndpoint    *Endpoint   `json:"dst_endpoint,omitempty"`
	Service        *Service    `json:"service,omitempty"`
	ProxyEndpoint  *Endpoint   `json:"proxy_endpoint,omitempty"`
	ConnectionInfo *Connection `json:"connection_info,omitempty"`
	HTTPRequest    *Request    `json:"http_request,omitempty"`
	Query          *Query      `json:"query,omitempty"`
	RcodeID        int         `json:"rcode_id,omitempty"`
	Application    *App        `json:"application,omitempty"`
	User           *User       `json:"user,omitempty"`
	Privileges     []string    `json:"privileges,omitempty"`
	Session        *Session    `json:"session,omitempty"`
	Actor          *Actor      `json:"actor,omitempty"`
	Device         *Device     `json:"device,omitempty"`
	Process        *Process    `json:"process,omitempty"`
	ExitCode       *int        `json:"exit_code,omitempty"`
	AuthProtocolID int         `json:"auth_protocol_id,omitempty"`
	AuthProtocol   string      `json:"auth_protocol,omitempty"`
	StatusID       int         `json:"status_id,omitempty"`
	Unmapped       *Unmapped   `json:"unmapped,omitempty"`
}

// Metadata names the OCSF version, the profiles the event declares and the product that recorded it.
type Metadata struct {
	Product  Product  `json:"product"`
	Profiles []string `json:"profiles,omitempty"`
	Version  string   `json:"version"`
}

// Product is o3s at its version.
type Product struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// Rule is what decided: the allowlist's entry that let an ask through, or the rule that turned it away, in its phase.
type Rule struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	Condition string `json:"condition,omitempty"`
}

// Service is the service an authentication is for, by its name.
type Service struct {
	Name string `json:"name"`
}

// Endpoint is one side of a connection, named, addressed or both.
type Endpoint struct {
	Hostname string `json:"hostname,omitempty"`
	IP       string `json:"ip,omitempty"`
	Name     string `json:"name,omitempty"`
	Port     int    `json:"port,omitempty"`
	SvcName  string `json:"svc_name,omitempty"`
}

// Connection is the way a connection runs.
type Connection struct {
	DirectionID  int    `json:"direction_id"`
	ProtocolName string `json:"protocol_name"`
}

// Request is a web request as the event names it, its query left out, since a secret may travel there.
type Request struct {
	Method string `json:"http_method"`
	URL    URL    `json:"url"`
}

// URL is where a request goes, its query left out.
type URL struct {
	Hostname string `json:"hostname"`
	Path     string `json:"path"`
	Port     int    `json:"port"`
	Scheme   string `json:"scheme"`
}

// Query is a name lookup.
type Query struct {
	Hostname string `json:"hostname"`
	Type     string `json:"type"`
}

// App is the program whose life an event records.
type App struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// User is who a grant goes to.
type User struct {
	Name string `json:"name"`
}

// Session is the span a grant holds for: the entry's ID, when it was asked, and when an allowed grant runs out.
type Session struct {
	UID            string `json:"uid"`
	CreatedTime    int64  `json:"created_time"`
	ExpirationTime int64  `json:"expiration_time,omitempty"`
}

// Unmapped holds what OCSF leaves to the product: the name of the secret the proxy swapped in, the sites it went to and
// the mode of a sign-in, the name standing in for the value, the approval the user answered, the job's run, or the
// signature a key gave.
type Unmapped struct {
	Secret   string    `json:"secret,omitempty"`
	Sites    []string  `json:"sites,omitempty"`
	Mode     string    `json:"mode,omitempty"`
	Approval *Approval `json:"approval,omitempty"`
	Job      *JobRun   `json:"job,omitempty"`
	// Signature is the signature the cage asked a key for.
	Signature *SignatureFields `json:"signature,omitempty"`
}

// Actor is who starts a process: o3s itself.
type Actor struct {
	AppName string `json:"app_name"`
}

// Device is the machine a process runs on, by the name o3s gives it, of a type o3s leaves unknown.
type Device struct {
	Name   string `json:"name"`
	TypeID int    `json:"type_id"`
}

// Process is one phase of a job's run as a process: its run's ID with the phase, and the job and phase by name.
type Process struct {
	Name string `json:"name"`
	UID  string `json:"uid"`
}

// JobRun is one phase of a host job's run: the run's ID, the job, the phase, the project and commit it runs at, and
// the plan it applies.
type JobRun struct {
	ID       string `json:"-"`
	Job      string `json:"name"`
	Phase    string `json:"phase"`
	Project  string `json:"project"`
	Commit   string `json:"commit"`
	PlanHash string `json:"plan_hash,omitempty"`
}

// SignatureFields name the key a signature asked for, the destination or namespace it was for, and the rule that
// decided it.
type SignatureFields struct {
	Key         string `json:"key"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Destination string `json:"destination,omitempty"`
	Namespace   string `json:"namespace,omitempty"`
	Rule        string `json:"rule"`
}

// Approval is what an answered entry opens: a key toward its destination or in its namespace, or a job at its commit
// and plan.
type Approval struct {
	Kind        string `json:"kind"`
	Key         string `json:"key,omitempty"`
	Destination string `json:"destination,omitempty"`
	Namespace   string `json:"namespace,omitempty"`
	Job         string `json:"job,omitempty"`
	Step        string `json:"step,omitempty"`
	Project     string `json:"project,omitempty"`
	Commit      string `json:"commit,omitempty"`
	PlanHash    string `json:"plan_hash,omitempty"`
	For         string `json:"for"`
}
