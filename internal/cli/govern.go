package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/knowblazer/knowblazer/internal/govern"
	"github.com/knowblazer/knowblazer/internal/repo"
)

// runGovern implements the read-only top-level "govern" command.
func runGovern(args []string, stdout io.Writer, stderr io.Writer) int {
	var opts govern.Options
	opts.VerifySources = true
	action := "all"
	jsonOutput := false
	repoRoot := ""

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help":
			fmt.Fprintln(stdout, "usage: knowblazer govern [lifecycle|review|all] [--repo <path>] [--topic <topic>] [--scope <scope>] [--verify-sources|--no-verify-sources] [--json]")
			fmt.Fprintln(stdout, "  Read-only inspection of experience lifecycle, provenance, supersedes links, and duplicate review groups.")
			fmt.Fprintln(stdout, "  Never writes, merges, deletes, or renames memory files.")
			return 0
		case arg == "--repo":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "govern: --repo requires a value")
				return 2
			}
			i++
			repoRoot = args[i]
		case strings.HasPrefix(arg, "--repo="):
			repoRoot = strings.TrimPrefix(arg, "--repo=")
		case arg == "--topic":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "govern: --topic requires a value")
				return 2
			}
			i++
			opts.Topic = args[i]
		case strings.HasPrefix(arg, "--topic="):
			opts.Topic = strings.TrimPrefix(arg, "--topic=")
		case arg == "--scope":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "govern: --scope requires a value")
				return 2
			}
			i++
			opts.Scope = args[i]
		case strings.HasPrefix(arg, "--scope="):
			opts.Scope = strings.TrimPrefix(arg, "--scope=")
		case arg == "--verify-sources":
			opts.VerifySources = true
		case arg == "--no-verify-sources":
			opts.VerifySources = false
		case arg == "--json":
			jsonOutput = true
		case arg == "--format":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "govern: --format requires a value")
				return 2
			}
			i++
			jsonOutput = strings.EqualFold(args[i], "json")
		case strings.HasPrefix(arg, "--format="):
			value := strings.TrimPrefix(arg, "--format=")
			if value != "json" && value != "text" {
				fmt.Fprintf(stderr, "govern: unsupported format: %s\n", value)
				return 2
			}
			jsonOutput = strings.EqualFold(value, "json")
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "govern: unknown flag: %s\n", arg)
			return 2
		default:
			switch strings.ToLower(arg) {
			case "all", "summary", "lifecycle", "review", "plan", "review-plan":
				if strings.EqualFold(arg, "review") || strings.EqualFold(arg, "plan") || strings.EqualFold(arg, "review-plan") {
					action = "review"
				} else if strings.EqualFold(arg, "lifecycle") {
					action = "lifecycle"
				} else {
					action = "all"
				}
			default:
				fmt.Fprintf(stderr, "govern: unknown action: %s\n", arg)
				return 2
			}
		}
	}

	if repoRoot == "" {
		repoRoot = os.Getenv("KNOWBLAZER_REPO")
	}
	if repoRoot == "" {
		if cwd, err := os.Getwd(); err == nil {
			if isGovernReadyDir(cwd) {
				repoRoot = cwd
			}
		}
	}
	if repoRoot == "" {
		fmt.Fprintln(stderr, "Knowblazer repo not found. Pass --repo or set KNOWBLAZER_REPO.")
		return 2
	}
	if err := repo.MustBeRepo(repoRoot); err != nil && !isGovernReadyDir(repoRoot) {
		fmt.Fprintf(stderr, "govern: invalid repo %s: %v\n", repoRoot, err)
		return 2
	}

	report, err := govern.Inspect(repoRoot, opts)
	if err != nil {
		fmt.Fprintf(stderr, "govern failed: %v\n", err)
		return 1
	}
	if jsonOutput {
		out := report
		if action == "lifecycle" {
			out.ReviewPlan = govern.Plan{ReadOnly: true, AutoMerge: false, Groups: []govern.DuplicateGroup{}, Items: []govern.ReviewItem{}}
		} else if action == "review" {
			out.Lifecycle = []govern.File{}
		}
		content, err := out.JSON()
		if err != nil {
			fmt.Fprintf(stderr, "govern json failed: %v\n", err)
			return 1
		}
		_, _ = stdout.Write(content)
		return 0
	}
	printGovernText(stdout, report, action)
	return 0
}

func isGovernReadyDir(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	if _, err := os.Stat(filepath.Join(path, ".knowblazer", "config.json")); err == nil {
		return true
	}
	if info, err := os.Stat(filepath.Join(path, "experience")); err == nil && info.IsDir() {
		return true
	}
	return false
}

func printGovernText(w io.Writer, report govern.Report, action string) {
	fmt.Fprintln(w, "Knowblazer Experience Governance (read-only)")
	fmt.Fprintln(w, "No files are modified, merged, deleted, or renamed.")
	if report.Topic != "" {
		fmt.Fprintf(w, "Topic filter: %s\n", report.Topic)
	}
	if report.Scope != "" {
		fmt.Fprintf(w, "Scope filter: %s\n", report.Scope)
	}
	fmt.Fprintln(w)

	if action != "review" {
		fmt.Fprintln(w, "Experience Lifecycle:")
		if len(report.Lifecycle) == 0 {
			fmt.Fprintln(w, "  No experience files found.")
		} else {
			fmt.Fprintf(w, "  Total: %d\n", report.Summary.Total)
			fmt.Fprintf(w, "  States: active=%d superseded=%d fresh=%d synthesized=%d consolidated=%d legacy=%d other=%d\n",
				report.Summary.Active, report.Summary.Superseded, report.Summary.Fresh,
				report.Summary.Synthesized, report.Summary.Consolidated, report.Summary.Legacy, report.Summary.Other)
			for _, f := range report.Lifecycle {
				fmt.Fprintf(w, "  %s\n", f.Path)
				if f.ID != "" {
					fmt.Fprintf(w, "    id: %s\n", f.ID)
				}
				fmt.Fprintf(w, "    lifecycle: %s (%s)", f.Lifecycle, f.State)
				if f.Legacy {
					fmt.Fprint(w, " legacy-safe")
				}
				fmt.Fprintln(w)
				if f.Verification != "" {
					fmt.Fprintf(w, "    verification: %s\n", f.Verification)
				}
				if f.Status != "" {
					fmt.Fprintf(w, "    status: %s\n", f.Status)
				}
				if f.Day != "" {
					fmt.Fprintf(w, "    day: %s\n", f.Day)
				}
				if len(f.Topic) > 0 {
					fmt.Fprintf(w, "    topics: %s\n", strings.Join(f.Topic, ", "))
				}
				if len(f.Scope) > 0 {
					fmt.Fprintf(w, "    scopes: %s\n", strings.Join(f.Scope, ", "))
				}
				if len(f.Sources) > 0 {
					fmt.Fprintf(w, "    provenance: %s\n", strings.Join(f.Sources, ", "))
				}
				if len(f.Supersedes) > 0 {
					fmt.Fprintf(w, "    supersedes: %s\n", strings.Join(f.Supersedes, ", "))
				}
				if len(f.SupersededBy) > 0 {
					fmt.Fprintf(w, "    superseded_by: %s\n", strings.Join(f.SupersededBy, ", "))
				}
				if len(f.MissingSources) > 0 {
					fmt.Fprintf(w, "    missing_sources: %s\n", strings.Join(f.MissingSources, ", "))
				}
				if len(f.InvalidSources) > 0 {
					fmt.Fprintf(w, "    invalid_sources: %s\n", strings.Join(f.InvalidSources, ", "))
				}
				if len(f.InvalidSupersedes) > 0 {
					fmt.Fprintf(w, "    invalid_supersedes: %s\n", strings.Join(f.InvalidSupersedes, ", "))
				}
			}
		}
		fmt.Fprintln(w)

		fmt.Fprintln(w, "Source Verification:")
		fmt.Fprintf(w, "  Checked: %d, verified: %d, missing: %d, invalid: %d\n",
			report.Sources.Checked, len(report.Sources.Verified), len(report.Sources.Missing), len(report.Sources.Invalid))
		for _, check := range report.Sources.Missing {
			fmt.Fprintf(w, "  %s -> %s (%s)\n", check.Path, check.Source, check.Status)
		}
		for _, check := range report.Sources.Invalid {
			fmt.Fprintf(w, "  %s -> %s (%s: %s)\n", check.Path, check.Source, check.Status, check.Detail)
		}
		fmt.Fprintln(w)

		fmt.Fprintln(w, "Supersedes:")
		fmt.Fprintf(w, "  Valid links: %d, invalid references: %d, conflicts: %d\n",
			len(report.Supersedes.Edges), len(report.Supersedes.InvalidRefs), len(report.Supersedes.Conflicts))
		for _, edge := range report.Supersedes.Edges {
			fmt.Fprintf(w, "  %s supersedes %s\n", edge.From, edge.To)
		}
		for _, ref := range report.Supersedes.InvalidRefs {
			fmt.Fprintf(w, "  INVALID %s -> %s: %s\n", ref.Path, ref.Ref, ref.Message)
		}
		for _, conflict := range report.Supersedes.Conflicts {
			fmt.Fprintf(w, "  CONFLICT %s: %s\n", conflict.Type, conflict.Message)
		}
		fmt.Fprintln(w)
	}

	if action != "lifecycle" {
		fmt.Fprintln(w, "Cross-day Review Plan (read-only; manual review only; never auto-merge):")
		fmt.Fprintf(w, "  Duplicate groups: %d\n", len(report.ReviewPlan.Groups))
		for _, group := range report.ReviewPlan.Groups {
			cross := ""
			if group.CrossDay {
				cross = ", cross-day"
			}
			fmt.Fprintf(w, "  %s (%s%s; action: %s; auto_merge: false)\n", group.ID, group.Reason, cross, group.Action)
			if len(group.Days) > 0 {
				fmt.Fprintf(w, "    days: %s\n", strings.Join(group.Days, ", "))
			}
			if len(group.Provenance) > 0 {
				fmt.Fprintf(w, "    provenance: %s\n", strings.Join(group.Provenance, ", "))
			}
			for _, member := range group.Members {
				fmt.Fprintf(w, "    - %s", member.Path)
				if member.Day != "" {
					fmt.Fprintf(w, " (day: %s", member.Day)
					if member.ID != "" {
						fmt.Fprintf(w, ", id: %s", member.ID)
					}
					fmt.Fprint(w, ")")
				} else if member.ID != "" {
					fmt.Fprintf(w, " (id: %s)", member.ID)
				}
				fmt.Fprintln(w)
				if len(member.Provenance) > 0 {
					fmt.Fprintf(w, "      provenance: %s\n", strings.Join(member.Provenance, ", "))
				}
			}
		}
		fmt.Fprintf(w, "  Review items: %d\n", len(report.ReviewPlan.Items))
		for _, item := range report.ReviewPlan.Items {
			if len(item.Paths) > 0 {
				fmt.Fprintf(w, "  - %s: %s [%s] (%s)\n", item.Type, item.Summary, strings.Join(item.Paths, ", "), item.Action)
			} else {
				fmt.Fprintf(w, "  - %s: %s (%s)\n", item.Type, item.Summary, item.Action)
			}
		}
		fmt.Fprintln(w, "  No automatic merge was performed.")
		fmt.Fprintln(w)
	}
}
