package app

import "github.com/Licoy/huncrow/internal/agents"

// aiChatAgents returns the detected agents shared with the AI settings page
// (aiAgentsState), starting detection on first use. It is empty until the
// first detection finishes.
func (w *Workbench) aiChatAgents() []agents.Agent {
	w.ensureAIAgentsDetected()
	if !w.aiAgents.loaded {
		return nil
	}
	return w.aiAgents.agents
}

// aiChatAgentsLoading reports whether the first agent detection is still pending.
func (w *Workbench) aiChatAgentsLoading() bool {
	return !w.aiAgents.loaded
}

// aiReadyAgents returns agents from list whose status is agents.Ready.
func aiReadyAgents(list []agents.Agent) []agents.Agent {
	ready := make([]agents.Agent, 0, len(list))
	for _, agent := range list {
		if agent.Status == agents.Ready {
			ready = append(ready, agent)
		}
	}
	return ready
}

// aiFindAgent returns the agent with the given ID from list.
func aiFindAgent(list []agents.Agent, id string) (agents.Agent, bool) {
	for _, agent := range list {
		if agent.ID == id {
			return agent, true
		}
	}
	return agents.Agent{}, false
}

// aiPickAgent selects the agent to use for a new chat: the user's header
// selection if still ready, otherwise agents.DefaultAgent.
func aiPickAgent(list []agents.Agent, selectedID, defaultID string) (agents.Agent, bool) {
	if selectedID != "" {
		if a, ok := aiFindAgent(list, selectedID); ok && a.Status == agents.Ready {
			return a, true
		}
	}
	id, ok := agents.DefaultAgent(list, defaultID)
	if !ok {
		return agents.Agent{}, false
	}
	return aiFindAgent(list, id)
}
