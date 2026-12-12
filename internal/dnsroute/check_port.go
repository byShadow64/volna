package dnsroute

import "errors"

// CheckPort exercises the identical exclusive TCP and UDP startup path in
// this process. No policy, upstream lookup or user-provided address is used.
func CheckPort() (string, error) {
	return checkPort(Listen)
}

func checkPort(open func(func(string) Route) (*Server, error)) (string, error) {
	refuse := func(string) Route { return Route{} }
	s, err := open(refuse)
	if err != nil {
		// Differentiate a port-specific conflict from failure to set up
		// sockets at all. Never install a rule pointing at a random port.
		control, problem := listen(0, nil, refuse)
		if problem != nil {
			return "", errors.Join(err, errors.New("На свободном порту TCP и UDP тоже недоступны."))
		}
		return "", errors.Join(err, errors.New("На другом порту TCP и UDP доступны."), control.Close())
	}
	return s.Addr().Addr().String(), s.Close()
}
