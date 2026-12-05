package jellyfin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

// An app that signs in several times at once from one device identifier
// keeps each token it was given, on one device: the device is listed once
// among the devices and the sessions, and its capabilities, its socket and
// its SyncPlay group are the same whichever token asks. Any of its tokens
// approves a Quick Connect request, and an API key is left alone. Its
// sign-out, with any token, ends every token, its socket and its SyncPlay
// membership.
func TestOverlappingSignInsFromOneDeviceShareIt(t *testing.T) {
	t.Parallel()
	s, admin, _ := administrated(t)
	tokens := make([]string, 4)
	failures := make(chan error, len(tokens))
	var signingIn sync.WaitGroup
	for i := range tokens {
		signingIn.Go(func() {
			request, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, s.url+"/Users/AuthenticateByName",
				strings.NewReader(`{"Username": "alice", "Pw": "correct horse"}`))
			request.Header.Set("Authorization", app("box", ""))
			request.Header.Set("Content-Type", "application/json")
			response, err := testClient.Do(request)
			if err != nil {
				failures <- err
				return
			}
			defer response.Body.Close()
			var result AuthenticationResult
			if err := json.NewDecoder(response.Body).Decode(&result); err != nil || response.StatusCode != http.StatusOK {
				failures <- fmt.Errorf("sign-in %d: %d %v", i, response.StatusCode, err)
				return
			}
			tokens[i] = result.AccessToken
		})
	}
	signingIn.Wait()
	close(failures)
	for err := range failures {
		t.Fatal(err)
	}
	if status, _ := s.call(http.MethodPost, "/Auth/Keys?app=Requests", admin, nil); status != http.StatusNoContent {
		t.Fatalf("making a key: %d", status)
	}
	var keys listResult[AuthenticationInfo]
	if _, body := s.call(http.MethodGet, "/Auth/Keys", admin, nil); json.Unmarshal(body, &keys) != nil || len(keys.Items) != 1 {
		t.Fatalf("keys: %s", body)
	}
	key := `MediaBrowser Token="` + keys.Items[0].AccessToken + `"`
	works := func(authorization string) bool {
		t.Helper()
		status, _ := s.call(http.MethodGet, "/Users/Me", authorization, nil)
		return status == http.StatusOK
	}
	for i, token := range tokens {
		if !works(app("box", token)) {
			t.Errorf("the token of sign-in %d is refused", i)
		}
	}

	// Capabilities reported with one token are the device's.
	if status, body := s.call(http.MethodPost, "/Sessions/Capabilities?playableMediaTypes=Video&supportedCommands=DisplayMessage,GoHome&supportsMediaControl=true",
		app("box", tokens[0]), nil); status != http.StatusNoContent {
		t.Fatalf("capabilities: %d %s", status, body)
	}
	if status, _ := s.call(http.MethodPost, "/Devices/Options?id=box-id", admin, map[string]string{"CustomName": "Living room"}); status != http.StatusNoContent {
		t.Fatalf("naming the device: %d", status)
	}
	var devices listResult[DeviceInfoDto]
	if _, body := s.call(http.MethodGet, "/Devices", admin, nil); json.Unmarshal(body, &devices) != nil {
		t.Fatalf("devices: %s", body)
	}
	listed := slices.DeleteFunc(devices.Items, func(d DeviceInfoDto) bool { return d.Id != "box-id" })
	if len(listed) != 1 || listed[0].CustomName == nil || *listed[0].CustomName != "Living room" || !listed[0].Capabilities.SupportsMediaControl {
		t.Fatalf("the device listed: %+v", listed)
	}
	var session string
	for i, token := range tokens {
		sessions := s.sessions(t, token, "deviceId=box-id")
		if len(sessions) != 1 || session != "" && sessions[0].Id != session || !sessions[0].Capabilities.SupportsMediaControl {
			t.Fatalf("sessions as sign-in %d: %+v", i, sessions)
		}
		session = sessions[0].Id
	}

	// The socket of one token gets the SyncPlay group another made, and the
	// commands sent to the session.
	socket, _, err := s.openSocket(t, tokens[1])
	if err != nil {
		t.Fatal(err)
	}
	if message := socket.next(t); message.MessageType != "ForceKeepAlive" {
		t.Fatalf("first message: %+v", message)
	}
	box := syncPlayApp{device: "box", token: tokens[2], socket: socket}
	if status, body := box.send(t, s, http.MethodPost, "/SyncPlay/New", map[string]any{"GroupName": "Movie night"}); status != http.StatusOK {
		t.Fatalf("new group: %d %s", status, body)
	}
	box.expect(t, "GroupJoined", "Stop")
	var groups []GroupInfoDto
	if _, body := s.call(http.MethodGet, "/SyncPlay/List", app("box", tokens[3]), nil); json.Unmarshal(body, &groups) != nil ||
		len(groups) != 1 || !slices.Equal(groups[0].Participants, []string{"alice"}) {
		t.Fatalf("groups: %s", body)
	}
	phone := app("phone", s.signIn("alice", "phone"))
	if status, body := s.call(http.MethodPost, "/Sessions/"+session+"/Command/GoHome", phone, nil); status != http.StatusNoContent {
		t.Fatalf("command: %d %s", status, body)
	}
	var command GeneralCommand
	if socket.command(t, "GeneralCommand", &command); command.Name != "GoHome" {
		t.Errorf("command: %+v", command)
	}
	request := initiated(t, s.call, "kitchen")
	if status, body := s.call(http.MethodPost, "/QuickConnect/Authorize?code="+request.Code, app("box", tokens[3]), nil); status != http.StatusOK {
		t.Errorf("Quick Connect approved with a token of the device: %d %s", status, body)
	}

	if status, _ := s.call(http.MethodPost, "/Sessions/Logout", app("box", tokens[2]), nil); status != http.StatusNoContent {
		t.Fatalf("sign-out: %d", status)
	}
	box.ended(t)
	for i, token := range tokens {
		if works(app("box", token)) {
			t.Errorf("the token of sign-in %d works after the device signed out", i)
		}
	}
	if _, body := s.call(http.MethodGet, "/SyncPlay/List", phone, nil); json.Unmarshal(body, &groups) != nil || len(groups) != 0 {
		t.Errorf("groups once the device signed out: %s", body)
	}
	if status, _ := s.call(http.MethodGet, "/Auth/Keys", key, nil); !works(phone) || status != http.StatusOK {
		t.Error("the sign-out of a device ended another device's token or an API key")
	}
}
