package recordermod

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// Reviewer is a backend's own review (improve: a review holding the step as its entry, with invited
// reviewers who accept or decline). Each call returns the one line to print, naming the backend's review and
// step. Without a Reviewer (git) review refuses and names the git way: a review of the branch into main.
type Reviewer interface {
	// HandOver puts the step a foton was made by up for review by these users, with a comment; a second
	// hand-over of a newer version joins the open review.
	HandOver(ctx context.Context, root, foton string, to []string, comment string) (string, error)
	// Decide approves or refuses the step a foton was made by, as the reviewer running it, with a comment.
	Decide(ctx context.Context, root, foton string, approve bool, comment string) (string, error)
}

var reviewer struct {
	sync.Mutex
	r Reviewer
}

// SetReviewer registers the backend's Reviewer for `cockpit recorder review` (call it from an init).
func SetReviewer(r Reviewer) {
	reviewer.Lock()
	defer reviewer.Unlock()
	reviewer.r = r
}

func currentReviewer() Reviewer {
	reviewer.Lock()
	defer reviewer.Unlock()
	return reviewer.r
}

// ReviewWord is one round of a backend's review of a step, for the story: handed-over, approved or refused,
// by whom, when, and the comment.
type ReviewWord struct {
	When    time.Time `json:"when"`
	By      string    `json:"by,omitempty"`
	Verdict string    `json:"verdict"` // handed-over | approved | refused
	Comment string    `json:"comment,omitempty"`
}

const gitReviewWay = "on git a step is reviewed with its branch: push the branch and ask for a review of it into main (a pull request); a reviewer signs with cockpit say reviews <foton>. Nothing was handed over."

// cmdReview is `cockpit recorder review --hand-over <foton> [--to <user>]… [--comment T]`,
// `review --approve <foton> [--comment T]` and `review --refuse <foton> --comment T`.
func cmdReview(ctx context.Context, args []string) error {
	var act, id, comment string
	var to []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		val := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("recorder review: %s needs a value", a)
			}
			i++
			return args[i], nil
		}
		switch a {
		case "--hand-over", "--approve", "--refuse":
			if act != "" {
				return fmt.Errorf("recorder review: one of --hand-over, --approve, --refuse")
			}
			v, err := val()
			if err != nil {
				return err
			}
			act, id = strings.TrimPrefix(a, "--"), v
		case "--to":
			v, err := val()
			if err != nil {
				return err
			}
			to = append(to, v)
		case "--comment":
			v, err := val()
			if err != nil {
				return err
			}
			comment = v
		default:
			return usage("review")
		}
	}
	if act == "" || id == "" {
		return usage("review")
	}
	if act == "refuse" && strings.TrimSpace(comment) == "" {
		return fmt.Errorf("recorder review --refuse: say why with --comment; nothing was decided")
	}
	if act != "hand-over" && len(to) > 0 {
		return fmt.Errorf("recorder review: --to goes with --hand-over")
	}
	rv := currentReviewer()
	if rv == nil {
		return &cockpit.Refusal{Code: "recorder.review.git", Reason: "recorder review --" + act + ": " + gitReviewWay}
	}
	c, err := open(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	root, err := repoRoot(ctx, c)
	if err != nil {
		return err
	}
	f, err := resolveFoton(ctx, c, id)
	if err != nil {
		return err
	}
	var line string
	if act == "hand-over" {
		line, err = rv.HandOver(ctx, root, f.ID, to, comment)
	} else {
		line, err = rv.Decide(ctx, root, f.ID, act == "approve", comment)
	}
	if err != nil {
		return err
	}
	fmt.Println(line)
	return nil
}

// reviewLine is one review round as the story prints it.
func reviewLine(r ReviewWord) string {
	line := strings.ReplaceAll(r.Verdict, "-", " ")
	if !r.When.IsZero() {
		line += " " + r.When.Local().Format("02.01. 15:04")
	}
	if r.By != "" {
		line += " by " + r.By
	}
	if r.Comment != "" {
		line += ": " + r.Comment
	}
	return line
}
