// Package state keeps devices in line with the settings users asked for.
//
// Topics follow the layout of the IOTMER ESP-IDF SDK:
//
//	{tenant}/{device}/cmd    backend -> device  {"v":7,"desired":{...}}
//	{tenant}/{device}/state  device -> backend  {"v":7,"reported":{...}}
//
// "v" in a state message is the last desired version the device processed.
package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Publisher sends one MQTT message. It must not block on the broker's
// acknowledgement, because OnState runs inside the MQTT message handler.
type Publisher func(topic string, payload []byte)

type Service struct {
	DB      *sql.DB
	Publish Publisher
}

type command struct {
	V       int64           `json:"v"`
	Desired json.RawMessage `json:"desired"`
}

type report struct {
	V        int64           `json:"v"`
	Reported json.RawMessage `json:"reported"`
}

// SetDesired merges patch into the desired state and sends the full result.
// If the device is offline the publish is lost, and OnState repairs that later.
func (s *Service) SetDesired(ctx context.Context, tenant, device string, patch json.RawMessage) (int64, error) {
	var c command
	err := s.DB.QueryRowContext(ctx, `
		UPDATE device_state
		SET desired = desired || $3::jsonb, desired_version = desired_version + 1
		WHERE tenant = $1 AND device = $2
		RETURNING desired_version, desired`,
		tenant, device, string(patch)).Scan(&c.V, &c.Desired)
	if err != nil {
		return 0, err
	}
	return c.V, s.send(tenant, device, c)
}

// OnState stores what the device reports and resends the desired state if the
// device is behind. Calls for one device must arrive in order.
func (s *Service) OnState(ctx context.Context, topic string, payload []byte) error {
	// Identity comes from the topic, which the broker's ACL enforces.
	// Never take it from the payload.
	parts := strings.Split(topic, "/")
	if len(parts) != 3 || parts[2] != "state" {
		return fmt.Errorf("unexpected topic %q", topic)
	}
	tenant, device := parts[0], parts[1]

	var r report
	if err := json.Unmarshal(payload, &r); err != nil {
		return err
	}
	if len(r.Reported) == 0 || r.Reported[0] != '{' || r.V < 0 {
		return errors.New("invalid state message")
	}

	// A device that is ahead means our database went back in time, for example
	// after a restore. Move past its version, or it would ignore us forever.
	var c command
	err := s.DB.QueryRowContext(ctx, `
		UPDATE device_state
		SET reported = $3::jsonb, reported_version = $4, reported_at = now(),
		    desired_version = CASE WHEN $4 > desired_version THEN $4 + 1 ELSE desired_version END
		WHERE tenant = $1 AND device = $2
		RETURNING desired_version, desired`,
		tenant, device, string(r.Reported), r.V).Scan(&c.V, &c.Desired)
	if err != nil {
		return err // sql.ErrNoRows: a device nobody registered
	}
	if c.V == r.V {
		return nil
	}
	return s.send(tenant, device, c)
}

func (s *Service) send(tenant, device string, c command) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	s.Publish(tenant+"/"+device+"/cmd", b)
	return nil
}
