package database

type Handle struct{}

func (Handle) For() int        { return 0 }
func (Handle) Connection() int { return Handle{}.For() }
