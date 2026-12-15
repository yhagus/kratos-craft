package biz

// Failure identifies an application failure independently of the transport.
type Failure string

func (f Failure) Error() string { return string(f) }

const Unavailable Failure = "SERVICE_UNAVAILABLE"
