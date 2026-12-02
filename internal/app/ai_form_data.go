package app

import (
	"maps"
	"strings"

	"github.com/Licoy/huncrow/internal/agents"
	"github.com/Licoy/huncrow/internal/settings"
	"github.com/Licoy/huncrow/internal/shellenv"
	"github.com/Licoy/huncrow/locales"
)

type aiAgentDraft struct {
	id, name, command, env string
	disabled               bool
	legacyEnv              map[string]string
}

type aiAgentValidation struct {
	id         string
	agent      settings.AIAgent
	idErr      string
	commandErr string
	envErr     string
}

func (v aiAgentValidation) valid() bool {
	return v.idErr == "" && v.commandErr == "" && v.envErr == ""
}

func newAIAgentDraft(id string, entry settings.AIAgent) *aiAgentDraft {
	entry = entry.Clone()
	env := strings.Join(lspEnvEntries(entry.Env), "\n")
	d := &aiAgentDraft{
		id:       id,
		name:     entry.Name,
		command:  shellenv.JoinCommandLine(entry.Command),
		env:      env,
		disabled: entry.Disabled,
	}
	if parsed, ok := parseLSPEnv(env); !ok || !maps.Equal(parsed, entry.Env) {
		d.legacyEnv = entry.Env
	}
	return d
}

func (d *aiAgentDraft) environment() (map[string]string, bool) {
	if d.legacyEnv != nil {
		return d.legacyEnv, true
	}
	return parseLSPEnv(d.env)
}

func aiAgentIDTaken(id string, user map[string]settings.AIAgent) bool {
	if isAIAgentPresetID(id) {
		return true
	}
	_, exists := user[id]
	return exists
}

func (d *aiAgentDraft) validate(oldID string, preset *agents.Preset, user map[string]settings.AIAgent) aiAgentValidation {
	isNew := oldID == ""
	id := oldID
	if isNew {
		id = strings.TrimSpace(d.id)
	}
	name := strings.TrimSpace(d.name)
	if preset != nil && name == preset.Name {
		name = ""
	}
	command, cmdParseErr := shellenv.SplitCommandLine(d.command)
	env, envOK := d.environment()
	entry := settings.AIAgent{
		Name:     name,
		Command:  command,
		Env:      env,
		Disabled: d.disabled,
	}

	var res aiAgentValidation
	res.id = id
	res.agent = entry

	idProbe := settings.AIAgent{Command: []string{"probe"}}
	if field, err := idProbe.Validate(id); err == nil && field == "" {
		if isNew && aiAgentIDTaken(id, user) {
			res.idErr = locales.AiAgentIDTaken()
		}
	} else if field == "id" && err != nil {
		res.idErr = locales.AiAgentInvalidID()
	}

	checkID := id
	if res.idErr != "" {
		checkID = "custom-agent"
		if preset != nil {
			checkID = preset.ID
		}
	}

	if cmdParseErr != nil {
		res.commandErr = locales.LspInvalidCommandLine()
	} else if field, err := (settings.AIAgent{Command: command}).Validate(checkID); field == "command" && err != nil {
		if len(command) == 0 {
			res.commandErr = locales.AiAgentCommandRequired()
		} else {
			res.commandErr = locales.AiAgentInvalidCommand()
		}
	}

	if !envOK {
		res.envErr = locales.LspInvalidEnv()
	} else if field, err := (settings.AIAgent{Command: []string{"probe"}, Env: env}).Validate(checkID); field == "env" && err != nil {
		res.envErr = locales.LspInvalidEnv()
	}

	if res.valid() {
		if field, err := entry.Validate(id); err != nil {
			switch field {
			case "id":
				res.idErr = locales.AiAgentInvalidID()
			case "command":
				res.commandErr = locales.AiAgentInvalidCommand()
			case "env":
				res.envErr = locales.LspInvalidEnv()
			}
		}
	}
	return res
}
