package main

// llm_empty.go — an answer that is no answer (the real-model run's hold 1:
// a stalling provider ended a streamed answer after 68 s with nothing in it,
// and the turn showed an empty bubble and no error). A model call whose
// answer has no text, no tool call and no usage is a failed call: no model
// said nothing there — the provider, or the stream, did — and nothing was
// billed. It is made again like any call that never got an answer: the
// call's quick retries, then the turn's own (llm_failed.go); a turn that
// still gets nothing stops with words the person reads ("The model answered
// nothing", the model and its provider, how many attempts). An answer with
// usage is the model's, even an empty one — it really said nothing, and was
// billed for it: it is taken as before, never made again (asking again
// would spend a call on the same nothing, a loop).
//
// The LLM connector (xbind's internal/llm) can't be the one to judge it: it
// relays the upstream's bytes as they come, its 200 and headers written
// before the answer's first byte, and parses no answer's content — only its
// usage. So the judgement is the caller's, which parses the wire.

import (
	"errors"
	"fmt"
	"strings"
)

var errLLMEmpty = errors.New("the model answered nothing")

// emptyAnswer reports a reply with no text, no tool call and no usage.
func emptyAnswer(rep LLMReply) bool {
	return strings.TrimSpace(asString(rep.Msg.Content)) == "" && len(rep.Msg.ToolCalls) == 0 &&
		rep.Usage.PromptTokens == 0 && rep.Usage.CompletionTokens == 0 && rep.Usage.TotalTokens == 0
}

// emptyErr is an empty answer's error: which model, through which provider
// (req.Via, "<provider>|<model>"), in which wire.
func emptyErr(req LLMRequest, wire string) error {
	prov, model, _ := strings.Cut(req.Via, "|")
	if model == "" {
		model = req.Model
	}
	who := model
	if prov != "" {
		who = model + " through " + prov
	}
	return fmt.Errorf("%w: %s ended its answer with no text, no tool call and no usage (%s wire)", errLLMEmpty, who, wire)
}

// emptyStopWords is what a turn that stopped on an empty answer says:
// attempts in all (the calls' own retries counted), over tries of the turn.
func emptyStopWords(err error, tries, attempts int) string {
	_, detail, _ := strings.Cut(err.Error(), errLLMEmpty.Error()+": ")
	if detail == "" {
		detail = err.Error()
	}
	return fmt.Sprintf("The model answered nothing: %s — %d attempts in %d tries, further apart each time. "+
		"Nothing is lost — write again and the conversation goes on from here. If it keeps happening, an admin can test the provider on /xbin/llm.",
		detail, attempts, tries)
}
