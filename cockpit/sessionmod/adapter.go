package sessionmod

// Adapter is what the core needs to know about the program a session runs. Claude Code's is ClaudeAdapter.
type Adapter interface {
	// Command is the program's command line for s: resume its session, or start a new one with s.ID.
	Command(s Session, resume bool) []string
	// Transcript is the file the program appends each turn to; a wake checks there that its text arrived.
	Transcript(s Session) string
	// Conversations lists the program session ids that already exist for dir, newest first.
	Conversations(dir string) []string
	// Trusted says whether the program will start in dir without asking; Trust makes it so.
	Trusted(dir string) bool
	Trust(dir string) error
	// Process is the program's process name: a hook looks for it among its ancestors.
	Process() string
	// Panel says whether pid is the program running in an editor panel rather than in a terminal.
	Panel(pid int) bool
	// Exit is the key sequence that ends the program, as tmux send-keys argument lists.
	Exit() [][]string
	// InputEmpty says, from the pane's text, that nothing is typed or queued in the program's input.
	InputEmpty(screen string) bool
	// Working says, from the pane's text, that the program is in a turn (it can be interrupted now).
	Working(screen string) bool
	// Idle says, from the pane's text, that the program waits at its prompt with nothing typed and no turn
	// running. False when the adapter can't tell.
	Idle(screen string) bool
	// Dialog says, from the pane's text, that the program waits at a dialog a person must answer (folder
	// trust, a feedback draft, a confirmation): no wake can go in until it is answered.
	Dialog(screen string) bool
	// KeepsTasks says, from the pane's text after Exit, that the program asks whether to stop background
	// tasks: then the session is left running.
	KeepsTasks(screen string) bool
}
