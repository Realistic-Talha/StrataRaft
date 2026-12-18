// Package proto defines every message exchanged between servers and clients.
//
// One flat struct is used for all message kinds so that a single gob stream can
// carry them without interface registration.
package proto

type MsgType uint8

const (
	// Client <-> server
	MClientReq MsgType = iota + 1
	MClientResp

	// Log replication. Scope tells whether it is in-domain (DL -> followers)
	// or global (GL -> Domain Leaders).
	MAppend
	MAppendResp

	// Elections
	MVote      // in-domain RequestVote
	MVoteResp  // in-domain vote reply
	MGVote     // global (Global Leader) RequestVote, sent to Domain Leaders
	MGVoteResp // global vote reply

	// CD-Raft specifics
	MGLMaj    // GL -> DLs: entries up to Index are on a majority of the GL domain
	MCommit   // GL -> DLs: global commit index
	MAnnounce // new Domain Leader announces itself to other domains

	// LeaseRaft (our extension): read leases
	MLeaseReq
	MLeaseGrant
	MRecv // lease holder -> GL and DLs: "I have received the log up to Index"

	// LeaseRaft write intents: the client's DL tells lease holders about a write
	// before the GL has ordered it, so they can block reads of that key.
	MIntent
	MIntentAck

	// Online placement (paper III-E): latency measurement and leader migration
	MPing
	MPong
	MTimeoutNow // old GL -> chosen DL: start a global election now (leadership transfer)
	MRelay      // PigPaxos: leader -> relay of a site, carrying that site's AppendEntries
	MRelayResp  // PigPaxos: relay -> leader, the site's aggregated AppendEntries replies
	MMAccept    // Mencius: coordinator (or revoker) -> all: accept value for slot Index (ballot Term)
	MMAcceptOK  // Mencius
	MMCommit    // Mencius: slot Index is chosen
	MMSkip      // Mencius: sender skips its slots in [Match, LastIndex) (empty range = heartbeat)
	MMPrepare   // Mencius revocation, phase 1
	MMPromise   // Mencius revocation, phase 1 reply
	MMReadIdx   // Mencius read: "what is the highest slot you have seen?"
	MMReadIdxOK
	MPreVote     // in-domain Pre-Vote (Raft thesis 9.6): "could I win term Term?"; changes no state
	MPreVoteResp // Pre-Vote reply
)

type Scope uint8

const (
	ScopeDomain Scope = iota
	ScopeGlobal
)

type Op uint8

const (
	OpNoop Op = iota
	OpPut
	OpGet
)

// Entry is one log entry. Term is the term of the leader that created it: the
// global term in CD-Raft/LeaseRaft, the (single) domain term in classic Raft.
type Entry struct {
	Term   uint64
	Index  uint64
	Op     Op
	Key    string
	Val    []byte
	Client int    // client endpoint to answer (Fast Return)
	Req    uint64 // client request id
	Origin int    // group (domain) of the client that issued it
	SentAt int64  // LeaseRaft: when the origin DL announced the write intent (0 = no intent)
}

type Msg struct {
	Type  MsgType
	Scope Scope
	From  int

	Term  uint64 // domain term
	GTerm uint64 // global term

	// replication
	Prev     uint64
	PrevTerm uint64
	Entries  []Entry
	Commit   uint64
	GLMaj    uint64
	Success  bool
	Match    uint64
	GroupMaj uint64
	NotDL    bool

	// elections
	LastIndex uint64
	LastTerm  uint64
	Granted   bool

	// leadership hints
	Leader  int // domain leader (or "who answered")
	GLeader int // global leader
	Group   int

	// client request / response
	Op     Op
	Key    string
	Val    []byte
	Client int
	Req    uint64
	Site   int
	OK     bool
	Local  bool // read was served from a local lease (LeaseRaft)
	Index  uint64

	// LeaseRaft leases
	SentAt   int64
	LeaseDur int64
	Holders  []int

	// online placement
	Transfer    bool      // vote request caused by a leadership transfer
	Count       uint64    // DL -> GL: reads served locally (cumulative)
	RTTs        []float64 // DL -> GL: measured RTT (ms) to every group, 0 = unknown
	LeaseGroups []int     // GL -> DLs: groups that should hold read leases
	HolderExp   []int64   // MTimeoutNow: lease expiry (unix ns) per entry of Holders

	// PigPaxos relaying
	To    int    // final destination of a relayed sub-message
	Relay int    // relay node id + 1 (0 = not relayed): where to send the reply
	Batch uint64 // relay batch id
	Sub   []*Msg // relayed sub-messages / aggregated replies
}
