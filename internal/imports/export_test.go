package imports

// SetTestHooks sets where a test forces an interleaving (before Start):
// afterClear runs in Update once the slot is held and failed/review are
// cleared; passDone after each loop pass; joining before an act waits to
// join an install of the same version.
func SetTestHooks(s *Service, afterClear func(tile string), passDone func(), joining func(tile string)) {
	s.hooks = testHooks{afterClear: afterClear, passDone: passDone, joining: joining}
}

// ShareFor is how long a check's answer serves the requests after it.
const ShareFor = shareFor
