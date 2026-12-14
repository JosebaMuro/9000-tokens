package main

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	git "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
	"github.com/sergi/go-diff/diffmatchpatch"
)

// `infinito git`: un git básico escrito en Go (go-git) para equipos sin git
// (Linux sin instalar, la app de Android si falla el de Termux). Entiende
// lo más habitual: init, clone, status, add, commit, log, diff, branch,
// checkout, switch, pull, push, fetch, remote, config, rev-parse, rm, show.

func runGitLite(args []string, stdout, stderr io.Writer) int {
	// Opciones globales que se ignoran (-c clave=valor, --no-pager).
	for len(args) > 0 {
		switch {
		case args[0] == "-c" && len(args) > 1:
			args = args[2:]
		case args[0] == "--no-pager" || strings.HasPrefix(args[0], "--git-dir") && false:
			args = args[1:]
		case args[0] == "-C" && len(args) > 1:
			if err := os.Chdir(args[1]); err != nil {
				fmt.Fprintln(stderr, "fatal:", err)
				return 128
			}
			args = args[2:]
		default:
			goto run
		}
	}
run:
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Fprintln(stdout, "infinito git (git integrado): init, clone, status, add, rm, commit, log, show, diff, branch, checkout, switch, fetch, pull, push, remote, config, rev-parse.")
		return 0
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Fprintln(stdout, "git version 2.0.0 (infinito git, go-git)")
		return 0
	}
	err := gitLite(args[0], args[1:], stdout, stderr)
	if err != nil {
		fmt.Fprintln(stderr, "fatal:", err)
		return 1
	}
	return 0
}

type gitFlags struct {
	pos   []string
	flags map[string]string
}

// parseGitFlags separa opciones (-m X, --depth=1, -b…) y argumentos.
func parseGitFlags(args []string, withValue ...string) gitFlags {
	g := gitFlags{flags: map[string]string{}}
	takes := map[string]bool{}
	for _, w := range withValue {
		takes[w] = true
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			g.pos = append(g.pos, args[i+1:]...)
			return g
		case strings.HasPrefix(a, "--") && strings.Contains(a, "="):
			k, v, _ := strings.Cut(a, "=")
			g.flags[k] = v
		case a == "-am" && takes["-m"] && i+1 < len(args):
			g.flags["-a"] = "true"
			g.flags["-m"] = args[i+1]
			i++
		case strings.HasPrefix(a, "-") && len(a) > 1:
			if takes[a] && i+1 < len(args) {
				g.flags[a] = args[i+1]
				i++
			} else if strings.HasPrefix(a, "-n") && len(a) > 2 && !strings.HasPrefix(a, "--") {
				g.flags["-n"] = a[2:]
			} else if len(a) > 2 && a[0] == '-' && a[1] != '-' && a[1] >= '0' && a[1] <= '9' {
				g.flags["-n"] = a[1:]
			} else {
				g.flags[a] = "true"
			}
		default:
			g.pos = append(g.pos, a)
		}
	}
	return g
}

func (g gitFlags) has(names ...string) bool {
	for _, n := range names {
		if _, ok := g.flags[n]; ok {
			return true
		}
	}
	return false
}

func (g gitFlags) get(names ...string) string {
	for _, n := range names {
		if v, ok := g.flags[n]; ok {
			return v
		}
	}
	return ""
}

func openRepo() (*git.Repository, error) {
	wd, _ := os.Getwd()
	r, err := git.PlainOpenWithOptions(wd, &git.PlainOpenOptions{DetectDotGit: true})
	if err != nil {
		return nil, errors.New("not a git repository (or any of the parent directories): .git")
	}
	return r, nil
}

// gitAuth saca usuario y token de la URL o de GIT_TOKEN / GITHUB_TOKEN.
func gitAuth(u string) transport.AuthMethod {
	if pu, err := url.Parse(u); err == nil && pu.User != nil {
		if pw, ok := pu.User.Password(); ok {
			return &githttp.BasicAuth{Username: pu.User.Username(), Password: pw}
		}
		if n := pu.User.Username(); n != "" {
			return &githttp.BasicAuth{Username: "x-access-token", Password: n}
		}
	}
	for _, k := range []string{"GIT_TOKEN", "GITHUB_TOKEN", "GH_TOKEN", "GITLAB_TOKEN"} {
		if t := os.Getenv(k); t != "" {
			return &githttp.BasicAuth{Username: "x-access-token", Password: t}
		}
	}
	return nil
}

func remoteAuth(r *git.Repository, name string) transport.AuthMethod {
	rem, err := r.Remote(name)
	if err != nil || len(rem.Config().URLs) == 0 {
		return gitAuth("")
	}
	return gitAuth(rem.Config().URLs[0])
}

func gitSignature(r *git.Repository) *object.Signature {
	name, mail := os.Getenv("GIT_AUTHOR_NAME"), os.Getenv("GIT_AUTHOR_EMAIL")
	if r != nil {
		if c, err := r.ConfigScoped(gitconfig.SystemScope); err == nil {
			if name == "" {
				name = c.User.Name
			}
			if mail == "" {
				mail = c.User.Email
			}
		}
	}
	if name == "" {
		name = "Infinito"
	}
	if mail == "" {
		mail = "infinito@localhost"
	}
	return &object.Signature{Name: name, Email: mail, When: time.Now()}
}

func gitLite(cmd string, args []string, out, prog io.Writer) error {
	switch cmd {
	case "init":
		g := parseGitFlags(args, "-b", "--initial-branch")
		dir := "."
		if len(g.pos) > 0 {
			dir = g.pos[0]
		}
		br := firstNonEmpty(g.get("-b", "--initial-branch"), "main")
		r, err := git.PlainInitWithOptions(dir, &git.PlainInitOptions{InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName(br)}})
		if err != nil {
			return err
		}
		_ = r
		abs, _ := filepath.Abs(filepath.Join(dir, ".git"))
		fmt.Fprintf(out, "Initialized empty Git repository in %s/\n", abs)
		return nil
	case "clone":
		g := parseGitFlags(args, "--depth", "-b", "--branch")
		if len(g.pos) == 0 {
			return errors.New("uso: git clone URL [carpeta]")
		}
		u := g.pos[0]
		dir := strings.TrimSuffix(filepath.Base(strings.TrimRight(u, "/")), ".git")
		if len(g.pos) > 1 {
			dir = g.pos[1]
		}
		o := &git.CloneOptions{URL: u, Auth: gitAuth(u), Progress: prog}
		if d, _ := strconv.Atoi(g.get("--depth")); d > 0 {
			o.Depth = d
			o.SingleBranch = true
		}
		if b := g.get("-b", "--branch"); b != "" {
			o.ReferenceName = plumbing.NewBranchReferenceName(b)
			o.SingleBranch = true
		}
		fmt.Fprintf(out, "Cloning into '%s'...\n", dir)
		_, err := git.PlainClone(dir, false, o)
		return err
	}
	r, err := openRepo()
	if err != nil {
		return err
	}
	switch cmd {
	case "status":
		wt, err := r.Worktree()
		if err != nil {
			return err
		}
		st, err := wt.Status()
		if err != nil {
			return err
		}
		if h, err := r.Head(); err == nil {
			fmt.Fprintf(out, "On branch %s\n", h.Name().Short())
		} else {
			fmt.Fprintln(out, "No commits yet")
		}
		if st.IsClean() {
			fmt.Fprintln(out, "nothing to commit, working tree clean")
			return nil
		}
		keys := make([]string, 0, len(st))
		for k := range st {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			s := st[k]
			fmt.Fprintf(out, "%c%c %s\n", s.Staging, s.Worktree, k)
		}
		return nil
	case "add":
		wt, err := r.Worktree()
		if err != nil {
			return err
		}
		g := parseGitFlags(args)
		if g.has("-A", "--all") || len(g.pos) == 0 || (len(g.pos) == 1 && g.pos[0] == ".") {
			return wt.AddWithOptions(&git.AddOptions{All: true})
		}
		for _, p := range g.pos {
			if strings.ContainsAny(p, "*?[") {
				if err := wt.AddGlob(p); err != nil {
					return err
				}
				continue
			}
			if _, err := wt.Add(p); err != nil {
				return err
			}
		}
		return nil
	case "rm":
		wt, err := r.Worktree()
		if err != nil {
			return err
		}
		g := parseGitFlags(args)
		for _, p := range g.pos {
			if g.has("--cached") {
				if _, err := wt.Remove(p); err != nil {
					return err
				}
				continue
			}
			if _, err := wt.Remove(p); err != nil {
				return err
			}
			_ = os.RemoveAll(p)
		}
		return nil
	case "commit":
		wt, err := r.Worktree()
		if err != nil {
			return err
		}
		g := parseGitFlags(args, "-m", "--message", "--author")
		msg := g.get("-m", "--message")
		if msg == "" {
			return errors.New("hace falta -m \"mensaje\"")
		}
		sig := gitSignature(r)
		h, err := wt.Commit(msg, &git.CommitOptions{All: g.has("-a", "--all"), Author: sig, AllowEmptyCommits: g.has("--allow-empty")})
		if err != nil {
			return err
		}
		head, _ := r.Head()
		br := "HEAD"
		if head != nil {
			br = head.Name().Short()
		}
		fmt.Fprintf(out, "[%s %s] %s\n", br, h.String()[:7], strings.SplitN(msg, "\n", 2)[0])
		return nil
	case "log":
		g := parseGitFlags(args, "-n", "--max-count")
		n, _ := strconv.Atoi(g.get("-n", "--max-count"))
		if n <= 0 {
			n = 20
		}
		head, err := r.Head()
		if err != nil {
			return errors.New("todavía no hay commits")
		}
		it, err := r.Log(&git.LogOptions{From: head.Hash()})
		if err != nil {
			return err
		}
		oneline := g.has("--oneline")
		i := 0
		return it.ForEach(func(c *object.Commit) error {
			if i >= n {
				return storer.ErrStop
			}
			i++
			if oneline {
				fmt.Fprintf(out, "%s %s\n", c.Hash.String()[:7], strings.SplitN(c.Message, "\n", 2)[0])
			} else {
				fmt.Fprintf(out, "commit %s\nAuthor: %s <%s>\nDate:   %s\n\n    %s\n\n", c.Hash, c.Author.Name, c.Author.Email,
					c.Author.When.Format("Mon Jan 2 15:04:05 2006 -0700"), strings.ReplaceAll(strings.TrimSpace(c.Message), "\n", "\n    "))
			}
			return nil
		})
	case "show":
		head, err := r.Head()
		if err != nil {
			return err
		}
		h := head.Hash()
		if len(args) > 0 {
			if x, err := r.ResolveRevision(plumbing.Revision(args[0])); err == nil {
				h = *x
			}
		}
		c, err := r.CommitObject(h)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "commit %s\nAuthor: %s <%s>\n\n    %s\n\n", c.Hash, c.Author.Name, c.Author.Email, strings.TrimSpace(c.Message))
		if p, err := c.Parent(0); err == nil {
			if patch, err := p.Patch(c); err == nil {
				fmt.Fprint(out, patch.String())
			}
		}
		return nil
	case "diff":
		return gitLiteDiff(r, parseGitFlags(args), out)
	case "branch":
		g := parseGitFlags(args)
		if len(g.pos) > 0 && !g.has("-d", "-D") {
			head, err := r.Head()
			if err != nil {
				return err
			}
			return r.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(g.pos[0]), head.Hash()))
		}
		if len(g.pos) > 0 {
			return r.Storer.RemoveReference(plumbing.NewBranchReferenceName(g.pos[0]))
		}
		head, _ := r.Head()
		it, err := r.Branches()
		if err != nil {
			return err
		}
		return it.ForEach(func(ref *plumbing.Reference) error {
			mark := "  "
			if head != nil && ref.Name() == head.Name() {
				mark = "* "
			}
			fmt.Fprintln(out, mark+ref.Name().Short())
			return nil
		})
	case "checkout", "switch":
		wt, err := r.Worktree()
		if err != nil {
			return err
		}
		g := parseGitFlags(args, "-b", "-c", "-B")
		create := firstNonEmpty(g.get("-b", "-c", "-B"))
		if create != "" {
			if err := wt.Checkout(&git.CheckoutOptions{Branch: plumbing.NewBranchReferenceName(create), Create: true, Keep: true}); err != nil {
				return err
			}
			fmt.Fprintf(out, "Switched to a new branch '%s'\n", create)
			return nil
		}
		if len(g.pos) == 0 {
			return errors.New("falta la rama")
		}
		target := g.pos[0]
		if _, err := r.Reference(plumbing.NewBranchReferenceName(target), true); err == nil {
			if err := wt.Checkout(&git.CheckoutOptions{Branch: plumbing.NewBranchReferenceName(target)}); err != nil {
				return err
			}
			fmt.Fprintf(out, "Switched to branch '%s'\n", target)
			return nil
		}
		// Rama remota con el mismo nombre: se crea la local.
		if ref, err := r.Reference(plumbing.NewRemoteReferenceName("origin", target), true); err == nil {
			if err := wt.Checkout(&git.CheckoutOptions{Branch: plumbing.NewBranchReferenceName(target), Hash: ref.Hash(), Create: true}); err != nil {
				return err
			}
			fmt.Fprintf(out, "Switched to a new branch '%s' (from origin)\n", target)
			return nil
		}
		// Archivos: git checkout -- archivo (o un commit).
		if h, err := r.ResolveRevision(plumbing.Revision(target)); err == nil {
			return wt.Checkout(&git.CheckoutOptions{Hash: *h})
		}
		return fmt.Errorf("no existe la rama ni el commit %s", target)
	case "fetch":
		g := parseGitFlags(args)
		name := "origin"
		if len(g.pos) > 0 {
			name = g.pos[0]
		}
		err := r.Fetch(&git.FetchOptions{RemoteName: name, Auth: remoteAuth(r, name), Progress: prog})
		if err == git.NoErrAlreadyUpToDate {
			return nil
		}
		return err
	case "pull":
		wt, err := r.Worktree()
		if err != nil {
			return err
		}
		g := parseGitFlags(args)
		name := "origin"
		if len(g.pos) > 0 {
			name = g.pos[0]
		}
		o := &git.PullOptions{RemoteName: name, Auth: remoteAuth(r, name), Progress: prog}
		if len(g.pos) > 1 {
			o.ReferenceName = plumbing.NewBranchReferenceName(g.pos[1])
		}
		err = wt.Pull(o)
		if err == git.NoErrAlreadyUpToDate {
			fmt.Fprintln(out, "Already up to date.")
			return nil
		}
		return err
	case "push":
		g := parseGitFlags(args)
		name := "origin"
		if len(g.pos) > 0 {
			name = g.pos[0]
		}
		o := &git.PushOptions{RemoteName: name, Auth: remoteAuth(r, name), Progress: prog, Force: g.has("-f", "--force")}
		if len(g.pos) > 1 {
			b := strings.TrimPrefix(g.pos[1], "HEAD:")
			src := b
			if strings.HasPrefix(g.pos[1], "HEAD:") {
				if h, err := r.Head(); err == nil {
					src = h.Name().Short()
				}
			}
			o.RefSpecs = []gitconfig.RefSpec{gitconfig.RefSpec("refs/heads/" + src + ":refs/heads/" + b)}
		}
		err := r.Push(o)
		if err == git.NoErrAlreadyUpToDate {
			fmt.Fprintln(out, "Everything up-to-date")
			return nil
		}
		return err
	case "remote":
		g := parseGitFlags(args)
		if len(g.pos) >= 3 && g.pos[0] == "add" {
			_, err := r.CreateRemote(&gitconfig.RemoteConfig{Name: g.pos[1], URLs: []string{g.pos[2]}})
			return err
		}
		if len(g.pos) >= 2 && (g.pos[0] == "remove" || g.pos[0] == "rm") {
			return r.DeleteRemote(g.pos[1])
		}
		if len(g.pos) >= 3 && g.pos[0] == "set-url" {
			c, err := r.Config()
			if err != nil {
				return err
			}
			rc, ok := c.Remotes[g.pos[1]]
			if !ok {
				return fmt.Errorf("no existe el remoto %s", g.pos[1])
			}
			rc.URLs = []string{g.pos[2]}
			return r.SetConfig(c)
		}
		rs, err := r.Remotes()
		if err != nil {
			return err
		}
		for _, rem := range rs {
			c := rem.Config()
			if g.has("-v") {
				for _, u := range c.URLs {
					fmt.Fprintf(out, "%s\t%s (fetch)\n%s\t%s (push)\n", c.Name, u, c.Name, u)
				}
			} else {
				fmt.Fprintln(out, c.Name)
			}
		}
		return nil
	case "config":
		g := parseGitFlags(args)
		if len(g.pos) == 0 {
			return errors.New("uso: git config clave [valor]")
		}
		c, err := r.Config()
		if err != nil {
			return err
		}
		key := strings.ToLower(g.pos[0])
		if len(g.pos) == 1 {
			switch key {
			case "user.name":
				fmt.Fprintln(out, c.User.Name)
			case "user.email":
				fmt.Fprintln(out, c.User.Email)
			default:
				sec, name, _ := strings.Cut(key, ".")
				fmt.Fprintln(out, c.Raw.Section(sec).Option(name))
			}
			return nil
		}
		switch key {
		case "user.name":
			c.User.Name = g.pos[1]
		case "user.email":
			c.User.Email = g.pos[1]
		default:
			sec, name, _ := strings.Cut(key, ".")
			c.Raw.Section(sec).SetOption(name, g.pos[1])
		}
		return r.SetConfig(c)
	case "rev-parse":
		g := parseGitFlags(args)
		if g.has("--show-toplevel") {
			wt, err := r.Worktree()
			if err != nil {
				return err
			}
			fmt.Fprintln(out, wt.Filesystem.Root())
			return nil
		}
		rev := "HEAD"
		if len(g.pos) > 0 {
			rev = g.pos[0]
		}
		if g.has("--abbrev-ref") {
			h, err := r.Head()
			if err != nil {
				return err
			}
			fmt.Fprintln(out, h.Name().Short())
			return nil
		}
		h, err := r.ResolveRevision(plumbing.Revision(rev))
		if err != nil {
			return err
		}
		s := h.String()
		if g.has("--short") {
			s = s[:7]
		}
		fmt.Fprintln(out, s)
		return nil
	}
	return fmt.Errorf("«git %s» no está en el git integrado de Infinito (instala git para usarlo)", cmd)
}

// gitLiteDiff: cambios del directorio de trabajo respecto a HEAD.
func gitLiteDiff(r *git.Repository, g gitFlags, out io.Writer) error {
	wt, err := r.Worktree()
	if err != nil {
		return err
	}
	st, err := wt.Status()
	if err != nil {
		return err
	}
	var tree *object.Tree
	if h, err := r.Head(); err == nil {
		if c, err := r.CommitObject(h.Hash()); err == nil {
			tree, _ = c.Tree()
		}
	}
	keys := make([]string, 0, len(st))
	for k, s := range st {
		if s.Worktree == git.Untracked {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	nameOnly := g.has("--name-only", "--stat", "--name-status")
	for _, k := range keys {
		if nameOnly {
			fmt.Fprintf(out, "%c\t%s\n", st[k].Worktree, k)
			continue
		}
		old := ""
		if tree != nil {
			if f, err := tree.File(k); err == nil {
				old, _ = f.Contents()
			}
		}
		b, _ := os.ReadFile(filepath.Join(wt.Filesystem.Root(), k))
		cur := string(b)
		fmt.Fprintf(out, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n", k, k, k, k)
		dmp := diffmatchpatch.New()
		a, bb, lines := dmp.DiffLinesToChars(old, cur)
		diffs := dmp.DiffCharsToLines(dmp.DiffMain(a, bb, false), lines)
		for _, d := range diffs {
			pfx := " "
			switch d.Type {
			case diffmatchpatch.DiffInsert:
				pfx = "+"
			case diffmatchpatch.DiffDelete:
				pfx = "-"
			default:
				continue // sin contexto, solo los cambios
			}
			for _, l := range strings.Split(strings.TrimSuffix(d.Text, "\n"), "\n") {
				fmt.Fprintln(out, pfx+l)
			}
		}
	}
	return nil
}
