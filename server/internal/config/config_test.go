package config

import "testing"

func TestSchedulerLocationDefaultsToProcessZone(t *testing.T) {
	location, err := Config{}.SchedulerLocation()
	if err != nil {
		t.Fatalf("empty location: %v", err)
	}
	if location == nil || location.String() != "Local" {
		t.Fatalf("location = %v, want Local", location)
	}
}

func TestSchedulerLocationLoadsIANAName(t *testing.T) {
	location, err := (Config{Asynq: AsynqConf{Location: "Asia/Shanghai"}}).SchedulerLocation()
	if err != nil {
		t.Fatalf("Asia/Shanghai: %v", err)
	}
	if location == nil || location.String() != "Asia/Shanghai" {
		t.Fatalf("location = %v, want Asia/Shanghai", location)
	}
}

func TestSchedulerLocationRejectsUnknownZone(t *testing.T) {
	if _, err := (Config{Asynq: AsynqConf{Location: "Mars/Olympus_Mons"}}).SchedulerLocation(); err == nil {
		t.Fatal("expected an error for an unknown IANA zone")
	}
}

func TestValidateBootstrapAdminRejectsPublicDefaults(t *testing.T) {
	for _, password := range []string{"", "Dragz123", "Admin12345!", "short1A!", "alllowercaseonly"} {
		c := Config{Bootstrap: BootstrapConf{AdminUsername: "admin", AdminPassword: password}}
		if err := c.ValidateBootstrapAdmin(); err == nil {
			t.Errorf("password %q: expected rejection", password)
		}
	}
	strong := Config{Bootstrap: BootstrapConf{AdminUsername: "admin", AdminPassword: "Replace_With_Strong_Passw0rd"}}
	if err := strong.ValidateBootstrapAdmin(); err != nil {
		t.Fatalf("strong password rejected: %v", err)
	}
	dev := Config{AllowDevSecrets: true, Bootstrap: BootstrapConf{AdminUsername: "admin", AdminPassword: "Dragz123"}}
	if err := dev.ValidateBootstrapAdmin(); err != nil {
		t.Fatalf("AllowDevSecrets should skip production password rules: %v", err)
	}
}
