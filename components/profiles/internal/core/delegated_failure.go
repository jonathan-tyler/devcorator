package core

// DelegatedFailure distinguishes an upstream operation's status from a failed prerequisite.
type DelegatedFailure struct {
	Err error
}

func (failure DelegatedFailure) Error() string {
	return failure.Err.Error()
}

func (failure DelegatedFailure) Unwrap() error {
	return failure.Err
}
