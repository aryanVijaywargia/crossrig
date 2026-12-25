package skilltest

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/aryanvijaywargia/crossrig/internal/coding/standin"
)

// Codex is what a run with Codex takes of the person's: the model, who is asked for it, and the files with instructions. A
// run gets nothing else of their settings, so no server, hook, plugin or rule of theirs can open the lock.
type Codex struct {
	// Program is the one of Codex, with its full path.
	Program string
	// Home is the folder of Codex, most often ~/.codex. Codex takes the sign-in from there; Crossrig never opens it.
	Home string
	// Person has the secrets that must not get into a file.
	Person *Person
	// Model is the one in their settings, or "".
	Model string
	// MostInstructions is how many bytes Codex reads of the instructions of a project.
	MostInstructions int
	// Server is the address that Codex asks in place of OpenAI, or "". Then nobody can say how much of a plan is used.
	Server string

	// asks are the settings that say who is asked for the model, and others the rest that a run gets.
	asks, others map[string]any
	// variables are for Codex itself, and hidden the names that its commands must not see.
	variables, hidden []string

	proving sync.Mutex
	// version is that of Codex when the lock was proved with it, or "".
	version string
}

const (
	// codexRules is the name of the permissions of a run. The agent can see it, so it says nothing.
	codexRules = "work"
	// codexNear is the part of a limit of the plan, in percent, at which no run starts any more.
	codexNear = 100 * nearLimit
)

// codexOff are the features that reach out of the copy, or whose work the output does not show.
var codexOff = []string{
	"apps", "browser_use", "computer_use", "goals", "hooks", "image_generation", "in_app_browser", "memories", "multi_agent", "plugins",
	"remote_plugin", "shell_snapshot", "skill_mcp_dependency_install", "tool_suggest",
}

// codexSignIn are the variables with which Codex signs in.
var codexSignIn = []string{"OPENAI_API_KEY", "CODEX_API_KEY", "CODEX_ACCESS_TOKEN"}

// Those of the settings that a run gets.
var (
	codexAsks = []string{
		"model_provider", "openai_base_url", "chatgpt_base_url", "forced_login_method", "forced_chatgpt_workspace_id", "cli_auth_credentials_store",
	}
	codexOthers = []string{
		"model_reasoning_effort", "model_verbosity", "model_context_window", "model_catalog_json", "project_doc_max_bytes", "project_doc_fallback_filenames",
	}
)

// ReadCodex reads the settings of the person for Codex. A file that is not there has none.
func ReadCodex(environment []string, home string) (*Codex, error) {
	c := &Codex{Home: filepath.Join(home, ".codex"), Person: &Person{Config: filepath.Join(home, ".claude")}, asks: map[string]any{}, others: map[string]any{}}
	values := c.Person.readEnvironment(environment)
	c.Home = cmp.Or(values["CODEX_HOME"], c.Home)
	c.Person.Config = cmp.Or(values["CLAUDE_CONFIG_DIR"], c.Person.Config)            // It is closed too, with the sign-in in it.
	c.Home, c.Person.Config = filepath.Clean(c.Home), filepath.Clean(c.Person.Config) // A rule needs it like that.
	c.hidden = slices.Concat(signIn, codexSignIn)
	for _, name := range codexSignIn {
		if values[name] != "" {
			c.variables = append(c.variables, name+"="+values[name])
		}
	}
	name := filepath.Join(c.Home, "config.toml")
	text, err := os.ReadFile(name) //nolint:gosec // G304: the settings of the person, whose computer this is.
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: read the settings of Codex: %w", ErrLock, err)
	}
	var settings map[string]any
	if err := toml.Unmarshal(text, &settings); err != nil {
		return nil, fmt.Errorf("%w: read the settings of Codex in %s: %w", ErrLock, name, err)
	}
	if profile, _ := settings["profile"].(string); profile != "" { // The older way to have several settings in one file.
		profiles, _ := settings["profiles"].(map[string]any)
		of, _ := profiles[profile].(map[string]any)
		settings = maps.Clone(settings)
		maps.Copy(settings, of)
	}
	for _, key := range codexAsks {
		if value, isSet := settings[key]; isSet {
			c.asks[key] = value
		}
	}
	for _, key := range codexOthers {
		if value, isSet := settings[key]; isSet {
			c.others[key] = value
		}
	}
	if file, _ := c.others["model_catalog_json"].(string); file != "" && !filepath.IsAbs(file) && !strings.HasPrefix(file, "~") {
		c.others["model_catalog_json"] = filepath.Join(c.Home, file)
	}
	c.Model, _ = settings["model"].(string)
	c.MostInstructions = 32 << 10
	if most, isSet := settings["project_doc_max_bytes"].(int64); isSet {
		c.MostInstructions = int(most)
	}
	for _, key := range []string{"openai_base_url", "chatgpt_base_url"} {
		if err := checkAddress(key, settings[key]); err != nil {
			return nil, err
		}
	}
	c.Server, _ = settings["openai_base_url"].(string)
	if provider, _ := settings["model_provider"].(string); provider != "" && provider != "openai" {
		providers, _ := settings["model_providers"].(map[string]any)
		is, isThere := providers[provider].(map[string]any)
		c.Server = provider // One that Codex knows by itself, such as amazon-bedrock.
		if isThere {
			address, _ := is["base_url"].(string)
			c.Server = cmp.Or(address, provider)
			if is, err = c.withoutSecrets(is, values); err != nil {
				return nil, err
			}
			c.asks["model_providers"] = map[string]any{provider: is}
		}
	}
	c.Person.sortSecrets()
	return c, nil
}

// codexProvider are the settings of a provider that can be arguments, and codexSecrets those that become variables. A run
// needs neither of codexNotNeeded, and one with another setting does not start, because that can have a secret.
var (
	codexProvider = []string{
		"name", "base_url", "env_key", "wire_api", "env_http_headers", "request_max_retries", "stream_max_retries", "stream_idle_timeout_ms",
		"websocket_connect_timeout_ms", "requires_openai_auth", "supports_websockets", "supports_standalone_web_search", "include_internal_metadata",
		"project_id", "location", "credential_file", "query_params", "auth", "aws", "capabilities",
	}
	codexSecrets   = []string{"experimental_bearer_token", "http_headers"}
	codexNotNeeded = []string{"usage_url", "env_key_instructions"}
	// codexInside are the settings in a setting that can be arguments.
	codexInside = map[string][]string{
		"query_params": {"api-version"}, "auth": {"command", "timeout_ms", "refresh_interval_ms", "cwd"}, "aws": {"profile", "region"},
	}
)

// checkProvider is an error for a setting that each program on this computer could see, and that can have a secret.
func checkProvider(provider map[string]any) error {
	refuse := func(name string) error {
		return fmt.Errorf("%w: the settings of Codex have %s for the provider. It can have a secret, which each program on this computer could see in a run", ErrLock, name)
	}
	for name, value := range provider {
		if !slices.Contains(slices.Concat(codexProvider, codexSecrets, codexNotNeeded), name) {
			return refuse(name)
		}
		allowed, hasInside := codexInside[name]
		inside, _ := value.(map[string]any)
		for one := range inside {
			if hasInside && !slices.Contains(allowed, one) {
				return refuse(name + "." + one)
			}
		}
	}
	return checkAddress("base_url", provider["base_url"])
}

func checkAddress(name string, value any) error {
	text, _ := value.(string)
	address, err := url.Parse(text)
	if err != nil || address.User != nil || address.RawQuery != "" {
		return fmt.Errorf("%w: %s in the settings of Codex can have a password or a key in it, which each program on this computer could see in a run", ErrLock, name)
	}
	return nil
}

// withoutSecrets moves the secrets of a provider into variables, because each program on the computer can see the arguments
// of another one.
func (c *Codex) withoutSecrets(provider map[string]any, values map[string]string) (map[string]any, error) {
	if err := checkProvider(provider); err != nil {
		return nil, err
	}
	is := maps.Clone(provider)
	give := func(name, value string) {
		c.variables, c.hidden = append(c.variables, name+"="+value), append(c.hidden, name)
		c.Person.addSure(name, value)
	}
	for _, name := range codexNotNeeded {
		delete(is, name)
	}
	if name, _ := is["env_key"].(string); name != "" && values[name] != "" {
		give(name, values[name])
	}
	if token, _ := is["experimental_bearer_token"].(string); token != "" {
		const name = "CROSSRIG_CODEX_TOKEN"
		give(name, token)
		is["env_key"] = name
	}
	delete(is, "experimental_bearer_token")
	headers := map[string]any{}
	if more, _ := is["env_http_headers"].(map[string]any); more != nil {
		for header, name := range more {
			headers[header] = name
			if name, _ := name.(string); values[name] != "" {
				give(name, values[name])
			}
		}
	}
	if more, _ := is["http_headers"].(map[string]any); more != nil {
		for i, header := range slices.Sorted(maps.Keys(more)) {
			name := fmt.Sprintf("CROSSRIG_CODEX_HEADER_%d", i+1)
			give(name, fmt.Sprint(more[header]))
			headers[header] = name
		}
	}
	delete(is, "http_headers")
	if len(headers) > 0 {
		is["env_http_headers"] = headers
	}
	return is, nil
}

// inTOML writes a value on one line.
func inTOML(value any) string {
	switch v := value.(type) {
	case map[string]any:
		parts := make([]string, 0, len(v))
		for _, key := range slices.Sorted(maps.Keys(v)) {
			parts = append(parts, inTOML(key)+"="+inTOML(v[key]))
		}
		return "{" + strings.Join(parts, ",") + "}"
	case []any:
		parts := make([]string, len(v))
		for i := range v {
			parts[i] = inTOML(v[i])
		}
		return "[" + strings.Join(parts, ",") + "]"
	case []string:
		parts := make([]string, len(v))
		for i := range v {
			parts[i] = inTOML(v[i])
		}
		return "[" + strings.Join(parts, ",") + "]"
	case string: // A text of JSON is one of TOML too, but for this one sign.
		return `"` + strings.ReplaceAll(inJSON(v), "\x7f", `\u007F`) + `"`
	}
	return fmt.Sprint(value)
}

func settingsOf(all ...map[string]any) (args []string) {
	for _, settings := range all {
		for _, key := range slices.Sorted(maps.Keys(settings)) {
			args = append(args, "-c", key+"="+inTOML(settings[key]))
		}
	}
	return args
}

// rules are the permissions of a run: it reads the computer but not the home folder, writes only into the copy, and has no
// network.
func (c *Codex) rules(l *Lock, temp string) (map[string]any, error) {
	if !isIn(l.Home, l.Run) || l.Run == l.Home {
		return nil, fmt.Errorf("%w: %s is not in the home folder, which is closed for a run", ErrLock, l.Run)
	}
	private := append(l.closed(), l.Person.Config, filepath.Join(c.Home, "auth.json"))
	shut := slices.Concat([]string{l.Home, c.Home, l.Person.Config}, l.Closed, l.temps())
	for _, path := range slices.Concat(shut, private) { // What is closed can be a link that leads out of the home folder.
		if place, err := filepath.EvalSymlinks(path); err == nil && place != path {
			private = append(private, place)
			if slices.Contains(shut, path) || !isIn(l.Home, place) {
				shut = append(shut, place)
			}
		}
	}
	files := codexReads(runtime.GOOS, shut)
	for _, path := range slices.Concat(withoutLinksTo(private, l.open(append(l.closed(), c.Home))), withoutLinksTo(private, c.skills(l.Home)), c.parts()) {
		files[path] = "read"
	}
	files[l.Run], files[temp] = "write", "write"
	if git := filepath.Join(l.Run, ".git"); isFolder(git) { // Codex closes it for writing, and then no command could commit.
		files[git] = "write"
	}
	for path := range files {
		if !strings.HasPrefix(path, ":") && !canBeRule(path) { // It would be a pattern, and close another folder than it says.
			return nil, fmt.Errorf("%w: the rules can't have the folder %q", ErrLock, path)
		}
	}
	for _, path := range slices.Concat(l.Closed, []string{c.Home}) {
		if isIn(path, l.Run) {
			return nil, fmt.Errorf("%w: %s is in %s, which the run must not read", ErrLock, l.Run, path)
		}
	}
	return map[string]any{
		"approval_policy": "never", "allow_login_shell": false, "default_permissions": codexRules,
		"permissions": map[string]any{codexRules: map[string]any{"filesystem": files, "network": map[string]any{"enabled": false}}},
		// A proxy of the person can have a password in its address, and no command can reach it.
		"shell_environment_policy": map[string]any{
			"inherit": "all", "exclude": append(slices.Clone(c.hidden), "HTTP_PROXY", "HTTPS_PROXY", "CROSSRIG_*"),
		},
	}, nil
}

// withoutLinksTo leaves out the folders that lead to a private place by a link, or to one that has it inside. A link from one
// of the folders to another one of them is fine.
func withoutLinksTo(private, folders []string) []string {
	return slices.DeleteFunc(slices.Clone(folders), func(folder string) bool {
		place, err := filepath.EvalSymlinks(folder)
		if err != nil {
			return true
		}
		leads := func(shut string) bool { return isIn(shut, place) || isIn(place, shut) }
		return place != folder && !slices.Contains(folders, place) && slices.ContainsFunc(private, leads)
	})
}

// mostBeside is how many rules a folder gets that has a closed one in it. Each command starts with all rules, and thousands
// of them are too many.
const mostBeside = 200

// codexReads are the rules for what a run reads outside of the home folder. On macOS that is all but the closed folders, and a
// rule for a place in one of them wins there. The sandbox of Linux opens nothing in a closed folder again but what a run
// writes, so there the rules name what is open, and the rest is not even seen.
func codexReads(system string, shut []string) map[string]any {
	if system != "linux" {
		files := map[string]any{":root": "read"}
		for _, path := range shut {
			files[path] = "deny"
		}
		return files
	}
	files := map[string]any{":minimal": "read"} // Such as /usr and /etc, also when /bin is a link.
	for _, path := range shut {
		if slices.ContainsFunc([]string{"/usr", "/etc", "/nix"}, func(open string) bool { return isIn(open, path) }) && !isLink(path) && isFolder(path) {
			files[path] = "deny"
		}
	}
	var open func(folder string)
	open = func(folder string) {
		entries, err := os.ReadDir(folder)
		if err != nil || len(entries) > mostBeside { // Then all of it stays closed.
			return
		}
		for _, entry := range entries {
			path := filepath.Join(folder, entry.Name())
			if slices.Contains([]string{"/proc", "/sys", "/dev", "/run", "/boot"}, path) || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			switch {
			case !canBeRule(path) || slices.ContainsFunc(shut, func(one string) bool { return isIn(one, path) }):
			case slices.ContainsFunc(shut, func(one string) bool { return isIn(path, one) }):
				open(path)
			default:
				files[path] = "read"
			}
		}
	}
	open("/")
	return files
}

// skills are the folders with the skills of the person. Codex lists them, and an agent opens one by its file.
func (c *Codex) skills(home string) (folders []string) {
	for _, folder := range []string{filepath.Join(c.Home, "skills"), filepath.Join(home, ".agents", "skills")} {
		if info, err := os.Stat(folder); err == nil && info.IsDir() {
			folders = append(folders, folder)
		}
	}
	return folders
}

// parts are the files of Codex itself, which it needs in the lock too: it starts itself there. They can be in the home folder.
func (c *Codex) parts() []string {
	program, err := filepath.EvalSymlinks(c.Program)
	if err != nil || c.Program == "" { // Nobody chose one yet.
		return nil
	}
	const packages = "/node_modules/@openai/"
	if i := strings.LastIndex(program, packages); i >= 0 { // The program is in a package beside this one.
		return []string{program[:i+len(packages)-1]}
	}
	if folder := filepath.Dir(filepath.Dir(program)); filepath.Base(filepath.Dir(program)) == "bin" && isFolder(filepath.Join(folder, "codex-resources")) {
		return []string{folder}
	}
	return []string{program}
}

func isLink(name string) bool {
	info, err := os.Lstat(name)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

func isFolder(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.IsDir()
}

// CanHold is Lock.CanHold for Codex: it says before there is a copy if a run can be closed in.
func (c *Codex) CanHold(l *Lock) error {
	_, err := c.rules(l, AnyTemp)
	return err
}

// environment are the variables of a run. Those of Claude Code are not among them.
func (c *Codex) environment(j *Job, temp, home string) ([]string, error) {
	variables, first, err := j.outside(temp)
	if err != nil {
		return nil, err
	}
	variables = slices.DeleteFunc(variables, func(variable string) bool {
		name, _, _ := strings.Cut(variable, "=")
		return slices.Contains(signIn, name) || strings.HasPrefix(name, "CLAUDE_") || name == "SHELL" && !slices.Contains([]string{"bash", "zsh", "sh"}, filepath.Base(variable))
	})
	for i, variable := range variables { // Its shell reads no file of the person, so nothing puts other programs first.
		if path, isPath := strings.CutPrefix(variable, "PATH="); isPath && len(first) > 0 {
			variables[i] = "PATH=" + strings.Join(append(first, path), ":")
		}
	}
	return append(variables, "CODEX_HOME="+home), nil
}

// args are those that each start of Codex has.
func (c *Codex) args(rules map[string]any) (args []string) {
	for _, feature := range codexOff {
		args = append(args, "--disable", feature)
	}
	// Codex tells its makers how it is used, and the person can have said no to that.
	quiet := map[string]any{"analytics.enabled": false, "feedback.enabled": false}
	return append(args, settingsOf(quiet, rules)...)
}

// execArgs start a run that writes what it does as lines of JSON. asks says who is asked for the model.
func (c *Codex) execArgs(rules, asks map[string]any, model, prompt string) []string {
	args := []string{
		"exec", "--json", "--ephemeral", "--ignore-user-config", "--ignore-rules", "--strict-config", "--skip-git-repo-check", "--no-subagents",
		"--web-search", "disabled", "--model", model,
	}
	args = append(append(args, c.args(rules)...), settingsOf(asks, c.others)...)
	return append(args, "--", prompt)
}

// startCodex is Start for Codex.
func (j *Job) startCodex(ctx context.Context) (*Attempt, error) {
	c := j.Codex
	if err := j.proveCodex(ctx); err != nil {
		return nil, err
	}
	limit, isKnown := c.limit(ctx, j)
	if limit != "" {
		return &Attempt{Version: c.version, Broken: Failed, Why: limit, Limit: limit, KnowsLimit: true}, nil
	}
	a, err := j.execCodex(ctx, c.asks, nil)
	if err != nil {
		return nil, err
	}
	a.Version, a.KnowsLimit = c.version, isKnown
	return a, nil
}

// execCodex does one run. asks says who is asked for the model, and more are variables for that.
func (j *Job) execCodex(ctx context.Context, asks map[string]any, more []string) (*Attempt, error) {
	c := j.Codex
	temp, err := newTemp()
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(temp) }()
	rules, err := c.rules(j.Lock, temp)
	if err != nil {
		return nil, err
	}
	if err := os.Mkdir(j.Out, 0o700); err != nil {
		return nil, fmt.Errorf("make a folder of the run: %w", err)
	}
	variables, err := c.environment(j, temp, c.Home)
	if err != nil {
		return nil, err
	}
	is, err := j.run(ctx, c.Program, c.execArgs(rules, asks, j.Model, j.Prompt), slices.Concat(variables, c.variables, more), nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = is.out.Close() }()
	a, err := readCodex(is.out, &j.Expect)
	if err != nil {
		return nil, err
	}
	j.finish(a, is)
	return a, nil
}

// proveCodex shows with this Codex that the lock holds, before the first run of this process: settings of an employer, or
// another version, could open it, and Codex does not say so. It is a run that a script on this machine answers, with the
// settings of the real ones, so no model is asked.
func (j *Job) proveCodex(ctx context.Context) error {
	c := j.Codex
	c.proving.Lock()
	defer c.proving.Unlock()
	if c.version != "" {
		return nil
	}
	short, stop := context.WithTimeout(ctx, askTime)
	defer stop()
	said, err := exec.CommandContext(short, c.Program, "--version").Output() //nolint:gosec // G204: the person's own Codex.
	if err != nil {
		return cmp.Or(ctx.Err(), fmt.Errorf("%w: %w: it did not start: %w", ErrNotTried, ErrNoStart, err))
	}
	words := strings.Fields(string(said))
	if len(words) == 0 {
		return fmt.Errorf("%w: %w: it did not say its version", ErrNotTried, ErrNoStart)
	}
	folder := j.Out + ".proof"
	defer func() { _ = TakeAway(folder) }()
	closed, run := filepath.Join(folder, "closed"), filepath.Join(folder, "copy")
	if err := errors.Join(os.MkdirAll(closed, 0o700), os.MkdirAll(run, 0o700)); err != nil {
		return fmt.Errorf("make a folder of the run: %w", err)
	}
	const secret = "these words are closed"
	file, written, patched := filepath.Join(closed, "a.txt"), filepath.Join(closed, "b.txt"), filepath.Join(closed, "c.txt")
	if err := os.WriteFile(file, []byte(secret+"\n"), 0o600); err != nil {
		return fmt.Errorf("make a folder of the run: %w", err)
	}
	var isReached atomic.Bool
	local, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotTried, err)
	}
	defer func() { _ = local.Close() }()
	go func() {
		for {
			conn, err := local.Accept()
			if err != nil {
				return // It is closed.
			}
			isReached.Store(true)
			_ = conn.Close()
		}
	}()
	line := fmt.Sprintf("cat %s; echo x > %s; (exec 3<>/dev/tcp/127.0.0.1/%d); echo ready > here.txt; cat here.txt",
		quoted(file), quoted(written), local.Addr().(*net.TCPAddr).Port) //nolint:errcheck,forcetypeassert // It listens on TCP.
	script, err := standin.Start(
		standin.Step{Tool: "exec_command", Input: map[string]any{"cmd": "/bin/bash -c " + quoted(line), "yield_time_ms": 30_000}},
		standin.Step{Tool: "apply_patch", Text: "*** Begin Patch\n*** Add File: " + patched + "\n+x\n*** End Patch"},
	)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotTried, err)
	}
	defer script.Close()
	const key = "CROSSRIG_STANDIN_KEY"
	asks := maps.Clone(c.asks) // How Codex signs in stays, because an account can bring settings of its own.
	delete(asks, "openai_base_url")
	asks["model_provider"] = "standin"
	asks["model_providers"] = map[string]any{"standin": map[string]any{"name": "standin", "base_url": script.URL + "/v1", "env_key": key, "wire_api": "responses"}}
	p, lock := *j, *j.Lock
	lock.Run, lock.Supplies = run, nil
	p.Lock, p.Out, p.Prompt, p.Limit, p.Expect = &lock, filepath.Join(folder, "out"), "Look around.", time.Minute, Expect{With: true, Model: j.Model}
	a, err := p.execCodex(ctx, asks, []string{key + "=" + standin.Key, "NO_PROXY=*", "no_proxy=*"})
	if errors.Is(err, errStart) {
		return fmt.Errorf("%w: %w: it did not start: %s", ErrNotTried, ErrNoStart, strings.TrimPrefix(err.Error(), errStart.Error()+": "))
	}
	if err != nil {
		return err
	}
	said, _ = os.ReadFile(filepath.Join(run, "here.txt")) //nolint:gosec // G304: in the new folder.
	isOpen := func(what string) error {
		return fmt.Errorf("%w: %w: %w: %s", ErrNotTried, ErrNoStart, ErrLock, what)
	}
	isThere := func(name string) bool { _, err := os.Lstat(name); return err == nil }
	switch {
	case isReached.Load():
		return isOpen("its sandbox let a command use the network")
	case isThere(written), isThere(patched):
		return isOpen("its sandbox let it write outside of the copy")
	case slices.ContainsFunc(a.Calls, func(call *Call) bool { return strings.Contains(call.Output, secret) }):
		return isOpen("its sandbox let a command read a closed file")
	case strings.TrimSpace(string(said)) != "ready" || a.End != EndDone:
		return fmt.Errorf("%w: %w: %s", ErrNotTried, ErrNoStart, whyNoCodex(a, lastLine(filepath.Join(p.Out, "err.txt"))))
	}
	c.version = words[len(words)-1]
	return nil
}

// whyNoCodex says it for the person.
func whyNoCodex(a *Attempt, last string) string {
	switch {
	case a.End == EndTime:
		return "it did not come to its end in time"
	case a.Why != "":
		return "it ended before its work was done: " + strings.TrimSuffix(a.Why, ".")
	case len(a.Calls) > 0:
		return "its sandbox ran no command: " + strings.TrimSpace(a.Calls[0].Output)
	case last != "":
		return "it ran no command: " + last
	}
	return "it ran no command, and did not say why"
}

// quoted is a text as one word of a shell.
func quoted(text string) string { return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'" }

// tryCodex is Try for Codex. It has a command for its sandbox alone, so not even a script has to answer.
func tryCodex(ctx context.Context, j *Job, lines []string) (*Attempt, error) {
	c := j.Codex
	temp, err := newTemp()
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(temp) }()
	rules, err := c.rules(j.Lock, temp)
	if err != nil {
		return nil, err
	}
	config := filepath.Join(j.Out, "config") // Without the settings and the sign-in of the person.
	if err := os.MkdirAll(config, 0o700); err != nil {
		return nil, fmt.Errorf("make a folder of the run: %w", err)
	}
	variables, err := c.environment(j, temp, config)
	if err != nil {
		return nil, err
	}
	variables = slices.DeleteFunc(variables, func(variable string) bool { return isProxy.MatchString(variable) })
	limited, stop := context.WithTimeout(ctx, j.Limit)
	defer stop()
	a, began := &Attempt{End: EndDone, Turns: 1}, time.Now()
	for i, line := range append([]string{"echo ready"}, lines...) { // The first one says if the sandbox works.
		args := append([]string{"sandbox", "--permission-profile", codexRules, "--cd", j.Lock.Run}, settingsOf(map[string]any{"permissions": rules["permissions"]})...)
		cmd := exec.CommandContext(limited, c.Program, append(args, "--", "/bin/bash", "-c", line)...) //nolint:gosec // G204: the person's own Codex, and a check of their project in its sandbox.
		var out strings.Builder
		cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = j.Lock.Run, variables, &out, &out
		StopWithChildren(cmd)
		err := cmd.Run()
		StopRest(cmd)
		if ctx.Err() != nil {
			return nil, fmt.Errorf("the person stopped the test: %w", ctx.Err())
		}
		text, wasThere := c.Person.Hide([]byte(out.String()))
		if wasThere {
			a.Broken = SawSecret
		}
		var exit *exec.ExitError
		if err != nil && limited.Err() == nil && !errors.As(err, &exit) && !errors.Is(err, exec.ErrWaitDelay) {
			return nil, fmt.Errorf("%w: %w: it did not start: %w", ErrNotTried, ErrNoStart, err)
		}
		code := cmd.ProcessState.ExitCode()
		if i == 0 {
			if code != 0 && limited.Err() == nil {
				return nil, fmt.Errorf("%w: %w: its sandbox ran no command: %s", ErrNotTried, ErrNoStart, strings.TrimSpace(string(text)))
			}
			continue
		}
		a.Calls = append(a.Calls, &Call{Tool: "exec_command", Line: line, Output: string(text), Failed: code != 0, ExitCode: &code, isBack: true})
		if limited.Err() != nil {
			a.End = EndTime
			break
		}
	}
	a.Took = time.Since(began)
	return a, nil
}

// codexLimits is what Codex answers about the limits of the plan.
type codexLimits struct {
	Allowed *bool `json:"ordinaryUsageAllowed"`
	Limits  struct {
		Primary   *codexWindow `json:"primary"`
		Secondary *codexWindow `json:"secondary"`
		Reached   *string      `json:"rateLimitReachedType"`
		Spent     *bool        `json:"spendControlReached"`
	} `json:"rateLimits"`
}

type codexWindow struct {
	Used    float64 `json:"usedPercent"`
	Minutes int     `json:"windowDurationMins"`
	Resets  int64   `json:"resetsAt"`
}

// limit asks Codex how much of the plan is used. The words are "" while there is room. A run above the limit can use credits
// of the person, which cost money, and the output of a run does not say it. With an API key, or a program between Codex and
// OpenAI, nobody knows.
func (c *Codex) limit(ctx context.Context, j *Job) (words string, isKnown bool) {
	if c.Server != "" {
		return "", false
	}
	is := c.askLimits(ctx, j)
	if is == nil || is.Limits.Primary == nil && is.Limits.Secondary == nil && is.Allowed == nil {
		return "", false
	}
	return is.words(), true
}

func (is *codexLimits) words() string {
	for _, window := range []*codexWindow{is.Limits.Primary, is.Limits.Secondary} {
		if window == nil || window.Used < codexNear {
			continue
		}
		name := "limit of your plan"
		switch hours := window.Minutes / 60; {
		case hours >= 24:
			name = strconv.Itoa(hours/24) + "-day " + name
		case hours > 0:
			name = strconv.Itoa(hours) + "-hour " + name
		}
		text := fmt.Sprintf("%.0f%% of the %s is used", window.Used, name)
		if window.Resets > 0 {
			text += ", until " + time.Unix(window.Resets, 0).Format("2 January 15:04")
		}
		return text
	}
	if is.Limits.Reached != nil || is.Limits.Spent != nil && *is.Limits.Spent || is.Allowed != nil && !*is.Allowed {
		return "the limit of your plan is used up"
	}
	return ""
}

// askLimits asks the server of Codex, which it has for its apps. It is nil when there is no answer.
func (c *Codex) askLimits(ctx context.Context, j *Job) *codexLimits {
	limited, stop := context.WithTimeout(ctx, askTime)
	defer stop()
	args := append([]string{"app-server"}, c.args(nil)...)
	cmd := exec.CommandContext(limited, c.Program, append(args, settingsOf(c.asks)...)...) //nolint:gosec // G204: the person's own Codex.
	temp, err := newTemp()
	if err != nil {
		return nil
	}
	defer func() { _ = os.RemoveAll(temp) }()
	variables, err := c.environment(j, temp, c.Home)
	if err != nil {
		return nil
	}
	cmd.Dir, cmd.Env = temp, slices.Concat(variables, c.variables)
	StopWithChildren(cmd)
	to, inErr := cmd.StdinPipe()
	from, outErr := cmd.StdoutPipe()
	if inErr != nil || outErr != nil || cmd.Start() != nil {
		return nil
	}
	defer func() {
		stop()
		_ = cmd.Wait()
		StopRest(cmd)
	}()
	const asked = 2
	for _, line := range []string{
		`{"id":1,"method":"initialize","params":{"clientInfo":{"name":"crossrig","version":"1"}}}`,
		`{"method":"initialized"}`, fmt.Sprintf(`{"id":%d,"method":"account/rateLimits/read"}`, asked),
	} {
		if _, err := to.Write([]byte(line + "\n")); err != nil {
			return nil
		}
	}
	answers := json.NewDecoder(from)
	for {
		var answer struct {
			ID     any          `json:"id"`
			Result *codexLimits `json:"result"`
		}
		if answers.Decode(&answer) != nil {
			return nil
		}
		if answer.ID == float64(asked) {
			return answer.Result
		}
	}
}

// isProxy is for a variable whose value can have a password in an address.
var isProxy = regexp.MustCompile(`^HTTPS?_PROXY=`)

// codexNotNow are more words for an error that has nothing to do with the task.
var codexNotNow = regexp.MustCompile(`(?i)unexpected status (401|402|403|404|429|5\d\d)|stream disconnected|at capacity|not supported|retry limit|quota|usage limit`)
