package watch

// Task is what happened between two markers of a session: one console command, one sourced
// file, one chunk. Everything here is an observation, not a declaration.
type Task struct {
	Script    string   `json:"script,omitempty"` // the session ran this file (R -f / Rscript)
	ScriptSHA string   `json:"script_sha256,omitempty"`
	Session   string   `json:"session,omitempty"` // set in views that span sessions (a whole project)
	ID        string   `json:"id"`
	Seq       int      `json:"seq"`
	Expr      string   `json:"expr"`
	Status    string   `json:"status"` // ok | err | - (tail after the last marker)
	Start     int64    `json:"start_ns"`
	End       int64    `json:"end_ns"`
	Origins   []Origin `json:"origins,omitempty"` // where the code came from (Positron, S6)
	Sources   []Source `json:"sources,omitempty"` // files run with source()/sys.source()
	Vars      []Var    `json:"vars,omitempty"`    // global variables the command created or changed (ktonrec)
	Derives   []Derive `json:"derives,omitempty"` // pharmpy modeling calls (ktonpharmpy): what derived from what
	// ModelOrigins: the model files it wrote through pharmpy and the files they were developed from
	ModelOrigins []ModelOrigin `json:"model_origins,omitempty"`
	Uses         []VarUse      `json:"uses,omitempty"` // variables of earlier tasks this one used (from its code)

	Inputs     []*Input    `json:"inputs"`
	Outputs    []*Output   `json:"outputs"`
	Temporary  []string    `json:"temporary,omitempty"`
	Missing    []string    `json:"missing,omitempty"` // tried to read, did not exist
	Listings   []string    `json:"dir_listings,omitempty"`
	Commands   []Command   `json:"commands,omitempty"`
	Parents    map[int]int `json:"parents,omitempty"`    // pid → parent pid of every traced process, forks without exec too
	Ops        []FileOp    `json:"ops,omitempty"`        // reads and writes of project files by process, in order (for calls)
	Unrecorded []Command   `json:"unrecorded,omitempty"` // started but never entered (static binary)
	Network    []Net       `json:"network,omitempty"`
	EnvFiles   int         `json:"environment_files"`
	PIDs       []int       `json:"pids"`

	run   string    // scriptRun: the command of the script run this task stands for
	typed string    // projectTasks: the command of the script run this task is a line of
	ran   []Command // projectTasks: that command
}

// Input is one version of a file a task read.
type Input struct {
	Path      string `json:"path"`
	Class     Class  `json:"class"`
	SHA256    string `json:"sha256"`
	Status    string `json:"status"` // observed | hashed-by-watcher | unhashed-large | gone
	PID       int    `json:"pid"`
	LastRead  int64  `json:"last_read_ns,omitempty"` // the task's last read of these bytes (AttachOrigins)
	Later     *Later `json:"later,omitempty"`        // written again by a later step (project views)
	From      []Ref  `json:"from,omitempty"`         // the earlier task that wrote this very file with these bytes
	SameAs    []Ref  `json:"same_as,omitempty"`      // other files earlier tasks wrote with the same bytes (not provenance)
	Rewritten bool   `json:"rewritten,omitempty"`    // the same task wrote this file afterwards: a scratch file, not data
	Now       string `json:"now,omitempty"`          // same | changed | gone, compared with disk when shown
}

// Output is a file a task left behind, with its content at the task's end.
type Output struct {
	Path        string `json:"path"`
	Class       Class  `json:"class"`
	SHA256      string `json:"sha256"`
	Status      string `json:"status"` // observed | hashed-by-watcher | unhashed-large
	Overwritten bool   `json:"overwritten_later,omitempty"`
	Later       *Later `json:"later,omitempty"`      // written again by a later step (project views)
	WrittenAt   int64  `json:"written_ns,omitempty"` // the last close after writing; 0 in older observations
	Now         string `json:"now,omitempty"`        // same | changed | gone, compared with disk when shown
}

// Ref points at an output of an earlier task.
type Ref struct {
	Session string `json:"session,omitempty"` // another session of the same project; empty: this one
	Task    string `json:"task"`
	Path    string `json:"path"`
}

type Command struct {
	PID     int    `json:"pid"`
	PPID    int    `json:"ppid"`
	Program string `json:"program"`
	Cmdline string `json:"cmdline"`
	Cwd     string `json:"cwd,omitempty"`
}

// FileOp is one read (r), opening for writing (w), finished write (c, with the hash it left),
// removal (d: deleted, or renamed away) or failed open (m: looked for, missing)
// of a project file by one process. Unlike Inputs it keeps reads of files the task wrote itself:
// inside a task, a tool reads what another one wrote (PsN writes psn.mod, nmfe reads it).
type FileOp struct {
	PID     int    `json:"pid"`
	Op      string `json:"op"`
	Path    string `json:"path"`
	SHA256  string `json:"sha256,omitempty"`
	Outside bool   `json:"outside,omitempty"` // not under the project
}

type Net struct {
	PID     int    `json:"pid"`
	Address string `json:"address"`
	Class   string `json:"class"` // loopback | unix | remote | background (the IDE's own traffic, not the step's)
	OK      bool   `json:"ok"`
	Why     string `json:"why,omitempty"` // for background: what showed it
	ts      int64
}

// Var is a variable a command left in the global environment: name, class, shape.
type Var struct {
	Name string `json:"name"`
	Desc string `json:"desc"` // class:shape, e.g. data.frame:6x3
	// Hash of its value (ktonrec, "md5:<hex>" of its serialization), or Skip: why it was not hashed
	// (excluded, pattern, class, size …, the person's filter); values.go
	Hash string `json:"hash,omitempty"`
	Skip string `json:"skip,omitempty"`
	// State against the session so far: new (a name not seen), changed (another value than its
	// last), same (the value it had before, computed again); empty without a hash
	State string `json:"state,omitempty"`
}

// Source is a file a task ran with source(); Class tells project files from R's own.
type Source struct {
	Path  string `json:"path"`
	Class Class  `json:"class"`
}

// Origin is where Positron says the executed code came from (onDidExecuteCode, S6).
type Origin struct {
	Kind      string `json:"kind"` // interactive | paste | script | notebook | …
	File      string `json:"file,omitempty"`
	StartLine int    `json:"start_line,omitempty"` // 1-based, 0 = unknown
	EndLine   int    `json:"end_line,omitempty"`
	Chunk     string `json:"chunk,omitempty"` // Quarto/Rmd chunk label or "#n"
	Code      string `json:"code,omitempty"`
	TS        int64  `json:"ts_ns"`
	Language  string `json:"language,omitempty"` // r | python
}
