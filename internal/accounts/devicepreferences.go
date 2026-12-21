package accounts

import "context"

// NetworkPlayback applies to movies and episodes on one network. A
// measured rate can influence the order, never grant more bandwidth.
type NetworkPlayback struct {
	MaxMbps  int  `json:"maxMbps"`
	Adaptive bool `json:"adaptive"`
}

type DevicePlayback struct {
	Home   NetworkPlayback `json:"home"`
	Remote NetworkPlayback `json:"remote"`
}

func (p DevicePlayback) For(local bool) NetworkPlayback {
	if local {
		return p.Home
	}
	return p.Remote
}

func (p DevicePlayback) Valid() bool {
	return p.Home.MaxMbps >= 0 && p.Home.MaxMbps <= 1000 && p.Remote.MaxMbps >= 0 && p.Remote.MaxMbps <= 1000
}

// SetDevicePlayback also invalidates the signed-in app's cached device.
func (s *Store) SetDevicePlayback(ctx context.Context, user, device ID, p DevicePlayback) error {
	if !p.Valid() {
		return ErrInvalidCapabilities
	}
	tag, err := s.db.Exec(ctx, `UPDATE devices SET home_mbps=$3,remote_mbps=$4,home_adaptive=$5,remote_adaptive=$6 WHERE id=$1 AND user_id=$2`,
		device, user, p.Home.MaxMbps, p.Remote.MaxMbps, p.Home.Adaptive, p.Remote.Adaptive)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	s.signIns.forgetDevice(device)
	return nil
}
