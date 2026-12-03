package rtsp

import (
	"context"
	"net/url"
)

// Tuners asks the server of address how many tuners it has, by DESCRIBE
// on its root, whose session name a tuner box writes them in (see
// tunersOf): 0 when it does not tell.
func Tuners(ctx context.Context, address string, o Options) (int, error) {
	target, err := parse(address)
	if err != nil {
		return 0, err
	}
	conn, err := o.Dial(ctx, "tcp", hostPort(target))
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	root := (&url.URL{Scheme: "rtsp", Host: target.Host, Path: "/"}).String()
	a, err := newControl(conn, o.UserAgent).exchange(ctx, answerWait, "DESCRIBE", root, header{"Accept", "application/sdp"})
	if err != nil {
		return 0, err
	}
	if a.status != 200 {
		return 0, nil
	}
	return parseDescription(a.body).tuners, nil
}
