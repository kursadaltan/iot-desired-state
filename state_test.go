package state

// Runs against a real broker and a real PostgreSQL; see test/run.sh.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"os"
	"sync"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func client(t *testing.T, id string, onConnect mqtt.OnConnectHandler) mqtt.Client {
	t.Helper()
	o := mqtt.NewClientOptions().AddBroker(os.Getenv("MQTT_URL")).SetClientID(id).
		SetCleanSession(true).SetOnConnectHandler(onConnect)
	c := mqtt.NewClient(o)
	if tok := c.Connect(); tok.Wait() && tok.Error() != nil {
		t.Fatal(tok.Error())
	}
	return c
}

// device behaves like device/main/main.c: clean session, state kept in RAM.
type device struct {
	mu     sync.Mutex
	c      mqtt.Client
	base   string
	v      int64
	values map[string]any
	seen   []int64 // versions received
}

func (d *device) handle(p []byte) {
	var m struct {
		V       int64
		Desired map[string]any
	}
	if json.Unmarshal(p, &m) != nil {
		return
	}
	d.mu.Lock()
	d.seen = append(d.seen, m.V)
	if m.V >= d.v {
		d.v = m.V
		for k, x := range m.Desired {
			d.values[k] = x
		}
	}
	d.mu.Unlock()
	d.report()
}

func (d *device) report() {
	d.mu.Lock()
	b, _ := json.Marshal(map[string]any{"v": d.v, "reported": d.values})
	c := d.c
	d.mu.Unlock()
	c.Publish(d.base+"/state", 1, false, b)
}

func boot(t *testing.T, tenant, id string, v int64) *device {
	d := &device{base: tenant + "/" + id, v: v, values: map[string]any{}}
	ready := make(chan struct{})
	client(t, tenant+"-"+id, func(c mqtt.Client) {
		d.mu.Lock()
		d.c = c
		d.mu.Unlock()
		c.Subscribe(d.base+"/cmd", 1, func(_ mqtt.Client, m mqtt.Message) { go d.handle(m.Payload()) })
		close(ready)
	})
	<-ready
	d.report()
	return d
}

func (d *device) snapshot() (int64, any, []int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.v, d.values["setpoint"], append([]int64(nil), d.seen...)
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatal("timeout: " + what)
}

func setup(t *testing.T) *Service {
	db, err := sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`TRUNCATE device_state`); err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: db}
	var c mqtt.Client
	s.Publish = func(topic string, b []byte) { c.Publish(topic, 1, false, b) }
	ready := make(chan struct{})
	c = client(t, "backend", func(c mqtt.Client) { close(ready) })
	<-ready
	c.Subscribe("+/+/state", 1, func(_ mqtt.Client, m mqtt.Message) {
		if err := s.OnState(context.Background(), m.Topic(), m.Payload()); err != nil {
			log.Print(m.Topic(), ": ", err)
		}
	}).Wait()
	t.Cleanup(func() { c.Disconnect(100); db.Close() })
	return s
}

func (s *Service) add(t *testing.T, tenant, dev string) {
	if _, err := s.DB.Exec(`INSERT INTO device_state (tenant, device) VALUES ($1,$2)`, tenant, dev); err != nil {
		t.Fatal(err)
	}
}

func (s *Service) set(t *testing.T, tenant, dev, patch string) {
	t.Helper()
	if _, err := s.SetDesired(context.Background(), tenant, dev, json.RawMessage(patch)); err != nil {
		t.Fatal(err)
	}
}

func (s *Service) converged(tenant, dev string, v int64) func() bool {
	return func() bool {
		var ok bool
		s.DB.QueryRow(`SELECT reported_version = desired_version AND desired_version = $3 AND reported @> desired
			FROM device_state WHERE tenant=$1 AND device=$2`, tenant, dev, v).Scan(&ok)
		return ok
	}
}

func TestOnlineDevice(t *testing.T) {
	s := setup(t)
	s.add(t, "acme", "d1")
	d := boot(t, "acme", "d1", 0)
	defer d.c.Disconnect(100)
	s.set(t, "acme", "d1", `{"setpoint":21.5}`)
	eventually(t, "converged", s.converged("acme", "d1", 1))
}

func TestOfflineDeviceGetsOnlyLatest(t *testing.T) {
	s := setup(t)
	s.add(t, "acme", "d1")
	for _, p := range []string{`{"setpoint":18}`, `{"mode":"eco"}`, `{"setpoint":23}`} {
		s.set(t, "acme", "d1", p)
	}
	d := boot(t, "acme", "d1", 0)
	defer d.c.Disconnect(100)
	eventually(t, "converged", s.converged("acme", "d1", 3))
	if _, sp, seen := d.snapshot(); sp != 23.0 || len(seen) != 1 {
		t.Fatalf("setpoint %v, versions received %v", sp, seen)
	}
}

func TestStaleCommandIgnored(t *testing.T) {
	s := setup(t)
	s.add(t, "acme", "d1")
	d := boot(t, "acme", "d1", 0)
	defer d.c.Disconnect(100)
	s.set(t, "acme", "d1", `{"setpoint":20}`)
	eventually(t, "v1", s.converged("acme", "d1", 1))
	s.set(t, "acme", "d1", `{"setpoint":25}`)
	eventually(t, "v2", s.converged("acme", "d1", 2))
	s.Publish("acme/d1/cmd", []byte(`{"v":1,"desired":{"setpoint":20}}`))
	eventually(t, "stale delivered", func() bool { _, _, n := d.snapshot(); return len(n) == 3 })
	if v, sp, _ := d.snapshot(); v != 2 || sp != 25.0 {
		t.Fatalf("v=%d setpoint=%v", v, sp)
	}
}

func TestRebootRestoresSettings(t *testing.T) {
	s := setup(t)
	s.add(t, "acme", "d1")
	d := boot(t, "acme", "d1", 0)
	s.set(t, "acme", "d1", `{"setpoint":22}`)
	eventually(t, "v1", s.converged("acme", "d1", 1))
	d.c.Disconnect(100)
	d = boot(t, "acme", "d1", 0) // RAM is empty again
	defer d.c.Disconnect(100)
	eventually(t, "restored", func() bool { _, sp, _ := d.snapshot(); return sp == 22.0 })
}

func TestDatabaseRestoredFromBackup(t *testing.T) {
	s := setup(t)
	s.add(t, "acme", "d1")
	s.set(t, "acme", "d1", `{"setpoint":19}`) // backup knows v1, device is at v9
	d := boot(t, "acme", "d1", 9)
	defer d.c.Disconnect(100)
	eventually(t, "converged past the device", s.converged("acme", "d1", 10))
}

func TestSameDeviceIDInTwoTenants(t *testing.T) {
	s := setup(t)
	s.add(t, "acme", "d1")
	s.add(t, "globex", "d1")
	a, g := boot(t, "acme", "d1", 0), boot(t, "globex", "d1", 0)
	defer a.c.Disconnect(100)
	defer g.c.Disconnect(100)
	s.set(t, "acme", "d1", `{"setpoint":30}`)
	eventually(t, "converged", s.converged("acme", "d1", 1))
	if _, sp, seen := g.snapshot(); sp != nil || len(seen) != 0 {
		t.Fatalf("other tenant's device received %v", seen)
	}
}

func TestRejectsBadInput(t *testing.T) {
	s := setup(t)
	for _, p := range []string{`x`, `{"v":1}`, `{"v":-1,"reported":{}}`, `{"v":1,"reported":[]}`} {
		if s.OnState(context.Background(), "acme/d1/state", []byte(p)) == nil {
			t.Errorf("accepted %s", p)
		}
	}
	if err := s.OnState(context.Background(), "acme/nobody/state", []byte(`{"v":0,"reported":{}}`)); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("unknown device: %v", err)
	}
}
