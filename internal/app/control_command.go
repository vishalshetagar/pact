package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/storage"
	"github.com/vishalshetagar/pact/internal/tui"
)

func controlCLI(c *cobra.Command, args []string) error {
	ctx := c.Context()
	name, _ := c.Flags().GetString("workstation")
	dir, e := location(ctx, name, c.Name())
	if e != nil {
		return e
	}
	store, e := storage.Open(dir)
	if e != nil {
		return e
	}
	defer store.Close()
	var ep endpoint
	var cfg Config
	if e = store.Get("config", &cfg); e != nil {
		return errors.New("no workstation here, use pact create first")
	}
	e = store.Get("endpoint", &ep)
	var cli *client
	if e == nil {
		cli, e = newClient(ctx, ep)
	}
	if e != nil && c.Name() != "status" && c.Name() != "logs" && c.Name() != "usage" {
		return fmt.Errorf("start pact host %q", cfg.Name)
	}
	switch c.Name() {
	case "run":
		var key string
		request, _ := c.Flags().GetString("request-id")
		if request == "" {
			request = project.NewID()
		}
		if e = cli.call("start", map[string]any{"goal": args[0], "request": request}, &key); e == nil {
			fmt.Println("Run", key, "started. Follow with pact status --watch")
		}
		return e
	case "retry", "recover", "reassign", "credit":
		var req intervention
		if c.Name() == "retry" {
			if failed, _ := c.Flags().GetBool("failed"); !failed {
				return errors.New("use pact retry --failed")
			}
		}
		if len(args) > 0 {
			req.ID = args[0]
			req.Target, _ = c.Flags().GetString("to")
		}
		if len(args) > 1 {
			req.Target = args[1]
		}
		return cli.call(c.Name(), req, nil)
	case "activity", "message", "inbox", "refresh", "pause", "resume", "leave", "revoke", "approvals", "approve", "reject", "enrollment", "history":
		return deviceCommands(c, cli, args)
	case "stop":
		return cli.call("stop", nil, nil)
	case "cancel":
		return cli.call("cancel", args[0], nil)
	}
	asJSON, _ := c.Flags().GetBool("json")
	watch, _ := c.Flags().GetBool("watch")
	if c.Name() == "status" && !asJSON && term.IsTerminal(int(os.Stdout.Fd())) && term.IsTerminal(int(os.Stdin.Fd())) && cli != nil {
		return tui.Run(ctx, func(st *project.Status) error { return cli.call("status", nil, st) })
	}
	if watch && asJSON {
		return errors.New("use either --json or --watch")
	}
	for {
		var st project.Status
		online := cli != nil && cli.call("status", nil, &st) == nil
		if !online {
			st.Name = cfg.Name
			st.Run, e = store.Latest()
			for i := range st.Run.Tasks {
				st.Run.Tasks[i].Token = ""
			}
			if e != nil {
				return e
			}
		}
		if c.Name() == "usage" {
			return json.NewEncoder(os.Stdout).Encode(st.Run.Report())
		}
		if c.Name() == "agents" {
			for _, w := range st.Workers {
				fmt.Printf("%s   %s   paused=%t   %q\n", w.Name, w.Capacity, w.Paused, w.Tools)
			}
			return nil
		}
		if c.Name() == "logs" {
			for _, line := range st.Run.Events {
				fmt.Println(project.CleanText(line))
			}
			return nil
		}
		if asJSON {
			return json.NewEncoder(os.Stdout).Encode(struct {
				project.Status
				Online bool `json:"online"`
			}{st, online})
		}
		if watch && term.IsTerminal(int(os.Stdout.Fd())) {
			fmt.Print("\033[2J\033[H")
		}
		if !online {
			fmt.Println("Offline · last saved state")
		}
		tui.Show(st)
		if !watch || !online {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}

func deviceCommands(c *cobra.Command, cli *client, args []string) error {
	var arg any = ""
	if len(args) > 0 {
		arg = args[0]
	}
	if c.Name() == "message" {
		to, _ := c.Flags().GetString("to")
		arg = project.Message{Text: args[0], To: to}
	}
	if c.Name() == "inbox" {
		after, _ := c.Flags().GetInt64("after")
		watch, _ := c.Flags().GetBool("watch")
		if watch {
			encoder := json.NewEncoder(os.Stdout)
			for {
				var notes []project.Note
				if err := cli.call("inbox", project.Message{After: after}, &notes); err != nil {
					return err
				}
				for _, n := range notes {
					if err := encoder.Encode(n); err != nil {
						return err
					}
					after = n.Sequence
				}
				if len(notes) == 60 {
					continue
				}
				select {
				case <-c.Context().Done():
					return nil
				case <-time.After(time.Second):
				}
			}
		}
		arg = project.Message{After: after}
	}
	if c.Name() == "history" {
		arg, _ = c.Flags().GetInt64("after")
	}
	var result any
	if e := cli.call(c.Name(), arg, &result); e != nil {
		return e
	}
	if result != nil {
		b, _ := json.MarshalIndent(result, "", "  ")
		fmt.Println(string(b))
	}
	return nil
}
