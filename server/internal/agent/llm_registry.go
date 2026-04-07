package agent

import (
	"fmt"

	"github.com/anthropics/wagent/internal/config"
)

// LLMRegistry manages named LLM instances.
type LLMRegistry struct {
	providers map[string]LLM
}

// NewLLMRegistry creates LLM instances from config.
func NewLLMRegistry(configs []config.LLMConfig) *LLMRegistry {
	r := &LLMRegistry{providers: make(map[string]LLM)}
	for _, cfg := range configs {
		switch cfg.Type {
		case "openai", "ollama":
			r.providers[cfg.Name] = NewOpenAILLM(cfg.BaseURL, cfg.APIKey, cfg.Model)
		case "anthropic":
			r.providers[cfg.Name] = NewAnthropicLLM(cfg.BaseURL, cfg.APIKey, cfg.Model)
		}
	}
	return r
}

// Get returns an LLM by name.
func (r *LLMRegistry) Get(name string) (LLM, error) {
	llm, ok := r.providers[name]
	if !ok {
		return nil, fmt.Errorf("unknown LLM provider: %s", name)
	}
	return llm, nil
}

// Register adds a custom LLM (useful for testing).
func (r *LLMRegistry) Register(name string, llm LLM) {
	r.providers[name] = llm
}

// Names returns all registered provider names.
func (r *LLMRegistry) Names() []string {
	names := make([]string, 0, len(r.providers))
	for k := range r.providers {
		names = append(names, k)
	}
	return names
}
