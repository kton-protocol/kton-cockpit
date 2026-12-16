package watch

import (
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
)

// The Quarto analyser (Quarto and R Markdown): a recorded command that renders a .qmd or .Rmd document is one
// step, the render, with the document as its command: `quarto render doc.qmd`, or the R call that rendered it
// (`rmarkdown::render("doc.Rmd")`, `quarto::quarto_render(…)`). Its inputs are the document and the project
// files the render read (chunks, includes, child documents, _quarto.yml, bibliography, images: whatever the
// recording saw opened), its outputs the files it left (the report, its _files folder); intermediates the
// render removed again (.knit.md and the like) are not there any more and drop out.
type quartoAnalyser struct{}

func (quartoAnalyser) Name() string     { return "quarto" }
func (quartoAnalyser) Language() string { return "Quarto" }
func (quartoAnalyser) Recognises(rel string) bool {
	return hasExt(rel, ".qmd", ".rmd")
}

// quartoRender is one render a task ran: the document, repository-relative, and the command that redoes it.
type quartoRender struct {
	doc, cmd string
}

var (
	rmarkdownRender = regexp.MustCompile(`\b(rmarkdown::render|render)\(\s*(?:input\s*=\s*)?["']([^"']+)["']`)
	quartoRRender   = regexp.MustCompile(`\b((?:quarto::)?quarto_render)\(\s*(?:input\s*=\s*)?["']([^"']+)["']`)
)

// quartoRenders are the renders of documents of the repository a task ran: `quarto render <doc>` among its
// commands, and rmarkdown::render / quarto::quarto_render in its code.
func quartoRenders(w *Workspace, t *Task) []quartoRender {
	var out []quartoRender
	seen := map[string]bool{}
	add := func(doc, cmd string) {
		if doc != "" && !seen[doc] && (quartoAnalyser{}).Recognises(doc) {
			seen[doc] = true
			out = append(out, quartoRender{doc: doc, cmd: cmd})
		}
	}
	for _, c := range t.Commands {
		f := toolcall.SplitCmdline(c.Cmdline)
		if len(f) < 3 || filepath.Base(f[0]) != "quarto" || f[1] != "render" || strings.HasPrefix(f[2], "-") {
			continue // `quarto render` of a whole project names no document: no single step to propose
		}
		doc := f[2]
		if !filepath.IsAbs(doc) && c.Cwd != "" {
			doc = filepath.Join(c.Cwd, doc)
		}
		rel := w.Rel(doc)
		if rel == "" {
			rel = readByName(w, t, f[2])
		}
		add(rel, "quarto render "+toolcall.ShellJoin([]string{rel}))
	}
	for _, re := range []*regexp.Regexp{quartoRRender, rmarkdownRender} {
		for _, m := range re.FindAllStringSubmatch(t.Expr, -1) {
			fn := m[1]
			if fn == "render" {
				fn = "rmarkdown::render"
			} else if fn == "quarto_render" {
				fn = "quarto::quarto_render"
			}
			// the path is R's, relative to its working directory, which the recording does not keep: the
			// document the render read by that name
			rel := readByName(w, t, m[2])
			add(rel, "Rscript -e "+toolcall.ShellJoin([]string{fn + `("` + rel + `")`}))
		}
	}
	return out
}

// readByName: the project file the task read that a path as written in code or on a command line names
// (the same path, or one ending in it), repository-relative; "" when it read none.
func readByName(w *Workspace, t *Task, name string) string {
	name = path.Clean(filepath.ToSlash(name))
	for _, in := range t.Inputs {
		if in.Class != ClassProject {
			continue
		}
		if p := filepath.ToSlash(in.Path); p == name || strings.HasSuffix(p, "/"+name) {
			if rel := w.Rel(in.Path); rel != "" {
				return rel
			}
		}
	}
	return ""
}

func (a quartoAnalyser) Propose(w Workspace) []HeuristicProposal {
	var out []HeuristicProposal
	for _, t := range w.Tasks {
		rs := quartoRenders(&w, t)
		if len(rs) == 0 {
			continue
		}
		var in, outs proposalFiles
		var cmds, docs []string
		for _, r := range rs {
			in.add(r.doc)
			cmds = append(cmds, r.cmd)
			docs = append(docs, r.doc)
		}
		ioOf(&w, t, &in, &outs)
		if len(outs.list) == 0 {
			continue // it left no file of the repository
		}
		p := HeuristicProposal{Inputs: in.without(&outs), Outputs: outs.list, Cmd: strings.Join(cmds, " && ")}
		p.Note = "a render the recorder saw (" + t.Session + ")"
		if len(rs) > 1 {
			p.Note += "; one command rendered " + strings.Join(docs, ", ") + ": their files are not told apart"
		}
		out = append(out, p)
	}
	return out
}
