package main

// llm_refused.go — what a person reads of a model call that failed for good:
// what happened in a sentence, whose it is to change and where, and when it
// passes by itself, if that is known. The answer as it came is no part of
// it: it goes on the turn's last step as its details (turnState.more).

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/sdk/llm"
)

// refusal is a failed call's error, read: on every wire the status and the
// provider's (or xbin's connector's) own message, whichever shape it had.
type refusal struct {
	Status  int
	Code    string // the error's code, else its type
	Message string // in the refusing side's words: one line, short ("" it gave none that reads)
	Raw     string // the answer as it came
	Back    time.Duration
}

// refusalWords is how much of a provider's message is said in the open.
const refusalWords = 240

func refusalOf(err error) refusal {
	r := refusal{Raw: strings.TrimSpace(err.Error())}
	var f *llmFailed
	if errors.As(err, &f) {
		r.Status, r.Back = f.Status, f.Back
	}
	var se *streamError
	if errors.As(err, &se) { // said inside an answer that had begun: it has no status
		r.Code = se.code
		if se.raw != "" {
			r.Raw = se.raw
		}
	}
	msg := r.Raw
	for _, p := range []string{"llm upstream error: ", "llm-gw call: ", "llm stream: "} {
		msg = strings.TrimPrefix(msg, p)
	}
	if r.Status != 0 && strings.HasPrefix(msg, "llm-gw ") { // "llm-gw 402 Payment Required: <body>"
		if _, body, ok := strings.Cut(msg, ":"); ok {
			msg = strings.TrimSpace(body)
		}
	}
	if e, ok := llm.ParseError([]byte(msg)); ok {
		if c, _ := e.Code.(string); c != "" {
			r.Code = c
		}
		r.Code = orStr(r.Code, e.Type)
		msg = orStr(e.Message, r.Code)
	} else if se != nil && se.raw != "" {
		msg = strings.TrimPrefix(se.msg, "llm upstream error: ")
	}
	if msg = strings.TrimSpace(msg); msg != "" && !strings.ContainsAny(msg[:1], "{[<") { // (JSON of another shape, a proxy's page: the details have it)
		r.Message = strings.TrimSuffix(flatClip(msg, refusalWords), ".")
	}
	return r
}

// said is the refusal in brackets: "402: the balance is used up".
func (r refusal) said() string {
	switch {
	case r.Status == 0:
		return orStr(r.Message, "no answer")
	case r.Message == "":
		return fmt.Sprintf("%d %s", r.Status, http.StatusText(r.Status))
	}
	return fmt.Sprintf("%d: %s", r.Status, r.Message)
}

// The end of what a stopped turn says.
const (
	keptWrite = "Nothing is lost: write again"
	keptGoOn  = keptWrite + " and the conversation goes on from here."
)

// llmStopWords is what a turn that stops on err says: what happened, whether
// trying again helps, who can change it and where, and that nothing is lost.
// tries is how many times the turn made the call, attempts how many times it
// went out in all (each call's own retries counted).
func llmStopWords(err error, tries, attempts int) string {
	var f *llmFailed
	if !errors.As(err, &f) {
		return err.Error()
	}
	if errors.Is(err, errLLMEmpty) {
		return emptyStopWords(err, tries, attempts) // llm_empty.go
	}
	r := refusalOf(err)
	switch {
	case strings.Contains(r.Raw, "xbin_llm_quota"):
		return quotaStopWords(r)
	case strings.Contains(r.Raw, "xbin_llm_") && !f.Transient:
		return "xbin's model connector refused the call (" + r.said() + "). An admin changes what it allows on /xbin/llm. " + keptWrite + " once that is done."
	case llm.UsedUp(r.Status, []byte(r.Raw)) || usedUpCode(r.Code):
		words := "The allowance of the account at the model's provider is used up"
		if r.Message != "" {
			words += ". The provider says: " + r.Message
		}
		if r.Back > 0 {
			words += ". It comes back in " + humanDur(int64(r.Back/time.Second))
		}
		return words + ". It is raised at the provider; an admin can set another provider or key on /xbin/llm. " + keptWrite + " then, or pick another model."
	case f.Transient:
		return fmt.Sprintf("The model's provider kept failing (%s): %d tries, further apart each time. %s If it keeps happening, an admin can test the provider on /xbin/llm.", r.said(), tries, keptGoOn)
	case f.Status == http.StatusUnauthorized || f.Status == http.StatusForbidden:
		return "The model's provider refused xbin's key or access (" + r.said() + "). Trying again won't help: an admin fixes the provider's key on /xbin/llm. " + keptWrite + " once that is done."
	case f.Status >= 400 && f.Status < 500:
		return "The model's provider refused the request (" + r.said() + "). Sending it again as it is won't help. " + keptWrite + " to try another way; if it repeats, an admin can check the model on /xbin/llm."
	case r.Message != "" && f.Status == 0:
		return "The model's provider ended its answer with an error: " + r.Message + ". " + keptGoOn
	}
	return "The model's provider failed (" + r.said() + "). " + keptGoOn
}

// usedUpCode: an error said inside a stream has no status, and its code may
// be all that says it.
func usedUpCode(code string) bool {
	return code != "" && llm.UsedUp(http.StatusTooManyRequests, []byte(code))
}

// quotaStopWords says the connector's own refusal: which allowance of whose
// is used up, when it comes back, and who can raise it.
func quotaStopWords(r refusal) string {
	words, raise := orStr(r.Message, "a quota on model use is used up"), "a workspace admin"
	if q := wsQuotaOf([]byte(rawBody(r.Raw))); q != nil {
		if q.LimitWords != "" {
			words = q.LimitWords + pickWord(q.Unit == "tokens", " are used up", " is used up")
			if t, err := time.Parse(time.RFC3339, q.Resets); err == nil {
				words += ". It resets on " + t.UTC().Format("2 Jan at 15:04") + " UTC"
			}
		}
		raise = q.Raise
	}
	return upperFirst(words) + ". " + upperFirst(raise) + " can raise the quota on /xbin/llm. " + keptWrite + " then."
}

// rawBody is the answer's body, without the status line before it.
func rawBody(raw string) string {
	if i := strings.IndexByte(raw, '{'); i > 0 {
		return raw[i:]
	}
	return raw
}

// refusalDetails is the answer as it came, for whoever wants it: laid out
// when it is JSON; "" when the words have all of it.
func refusalDetails(err error, words string) string {
	var f *llmFailed
	if !errors.As(err, &f) {
		return ""
	}
	raw := refusalOf(err).Raw
	head, body := raw, ""
	if i := strings.IndexByte(raw, '{'); i >= 0 {
		var v any
		if json.Unmarshal([]byte(raw[i:]), &v) == nil {
			if b, err := json.MarshalIndent(v, "", "  "); err == nil {
				head, body = strings.TrimSuffix(strings.TrimSpace(raw[:i]), ":"), string(b)
			}
		}
	}
	head = strings.TrimSuffix(strings.TrimPrefix(head, "llm-gw "), ":")
	if body == "" && strings.Contains(words, head) {
		return ""
	}
	return clip(strings.TrimSpace(head+"\n"+body), 4000)
}
