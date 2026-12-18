//go:build windows

package main

import (
	"encoding/json"
	"errors"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"
)

type NetDevice struct {
	IP, MAC, Name string
}

type NetAdapter struct {
	Name, Desc, MAC, IP string
	Wired               bool
	WoL                 string // Enabled / Disabled / Unsupported / ""
	Armed               bool   // mag de pc wekken (powercfg)
}

type PCNet struct {
	Adapters    []NetAdapter
	FastStartup bool
}

const neighScript = `$ErrorActionPreference='SilentlyContinue'
[Console]::OutputEncoding=[Text.Encoding]::UTF8
$n=@(Get-NetNeighbor -AddressFamily IPv4 | ? { $_.State -in 'Reachable','Stale','Delay','Probe','Permanent' -and $_.LinkLayerAddress -and $_.LinkLayerAddress -notmatch '^(00-00-00-00-00-00|FF-FF-FF-FF-FF-FF|01-00-5E)' -and $_.IPAddress -notmatch '^(224|239|255)\.' } | % {[pscustomobject]@{IP=$_.IPAddress;MAC=$_.LinkLayerAddress}})
ConvertTo-Json -Compress -InputObject $n`

// NetDevices zoekt apparaten op je netwerk (IP, MAC, naam).
func (a *App) NetDevices() ([]NetDevice, error) {
	pokeSubnet()
	time.Sleep(1500 * time.Millisecond)
	out, err := runOut(psArgs(neighScript))
	if err != nil {
		return nil, err
	}
	var list []NetDevice
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &list); err != nil {
		return nil, errors.New("kon de netwerklijst niet lezen")
	}
	seen := map[string]bool{}
	var res []NetDevice
	for _, d := range list {
		if seen[d.IP] {
			continue
		}
		seen[d.IP] = true
		d.MAC = strings.ToUpper(d.MAC)
		res = append(res, d)
	}
	var wg sync.WaitGroup
	for i := range res {
		wg.Add(1)
		go func(i int) { defer wg.Done(); res[i].Name = reverseName(res[i].IP) }(i)
	}
	wg.Wait()
	sort.Slice(res, func(i, j int) bool { return ipNum(res[i].IP) < ipNum(res[j].IP) })
	return res, nil
}

func ipNum(ip string) uint32 {
	var n uint32
	for _, p := range strings.Split(ip, ".") {
		v := 0
		for _, c := range p {
			v = v*10 + int(c-'0')
		}
		n = n<<8 | uint32(v)
	}
	return n
}

// PingAll: welke apparaten antwoorden nu (staan aan)?
func (a *App) PingAll(ips []string) map[string]bool {
	res := map[string]bool{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, ip := range ips {
		ip = strings.TrimSpace(ip)
		if ip == "" || strings.ContainsAny(ip, " &|;\"'") {
			continue
		}
		wg.Add(1)
		go func(ip string) {
			defer wg.Done()
			c := exec.Command("ping", "-n", "1", "-w", "900", ip)
			hideWindow(c)
			out, _ := c.Output()
			ok := strings.Contains(strings.ToUpper(string(out)), "TTL=")
			mu.Lock()
			res[ip] = ok
			mu.Unlock()
		}(ip)
	}
	wg.Wait()
	return res
}

const pcNetScript = `$ErrorActionPreference='SilentlyContinue'
[Console]::OutputEncoding=[Text.Encoding]::UTF8
$armed=(powercfg /devicequery wake_armed) -join "|"
$a=@(Get-NetAdapter -Physical | ? Status -eq 'Up' | % {
  $pm=Get-NetAdapterPowerManagement -Name $_.Name
  $ip=(Get-NetIPAddress -InterfaceIndex $_.ifIndex -AddressFamily IPv4 | select -First 1).IPAddress
  [pscustomobject]@{Name=$_.Name;Desc=$_.InterfaceDescription;MAC=$_.MacAddress;IP="$ip";Wired=($_.PhysicalMediaType -eq '802.3');WoL="$($pm.WakeOnMagicPacket)";Armed=($armed -like "*$($_.InterfaceDescription)*")}
})
$fs=(Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Power').HiberbootEnabled
ConvertTo-Json -Compress -Depth 3 -InputObject ([pscustomobject]@{Adapters=$a;FastStartup=($fs -eq 1)})`

// ThisPC: netwerkkaarten van deze pc en of Wake-on-LAN aan staat.
func (a *App) ThisPC() (PCNet, error) {
	var p PCNet
	out, err := runOut(psArgs(pcNetScript))
	if err != nil {
		return p, err
	}
	err = json.Unmarshal([]byte(strings.TrimSpace(out)), &p)
	return p, err
}

// wolState: aan als elke bekabelde, verbonden netwerkkaart wekken via het netwerk toestaat.
func wolState() bool {
	p, err := (&App{}).ThisPC()
	if err != nil {
		return false
	}
	wired := 0
	for _, ad := range p.Adapters {
		if !ad.Wired {
			continue
		}
		wired++
		if !strings.EqualFold(ad.WoL, "Enabled") || !ad.Armed {
			return false
		}
	}
	return wired > 0
}

const wolOnScript = `$ErrorActionPreference='SilentlyContinue'
foreach($ad in @(Get-NetAdapter -Physical | ? { $_.Status -eq 'Up' -and $_.PhysicalMediaType -eq '802.3' })){
  Set-NetAdapterPowerManagement -Name $ad.Name -WakeOnMagicPacket Enabled -NoRestart
  foreach($k in '*WakeOnMagicPacket','S5WakeOnLan','EnablePME','WakeFromS5','*ModernStandbyWoLMagicPacket'){
    if(Get-NetAdapterAdvancedProperty -Name $ad.Name -RegistryKeyword $k){ Set-NetAdapterAdvancedProperty -Name $ad.Name -RegistryKeyword $k -RegistryValue 1 -NoRestart }
  }
  powercfg /deviceenablewake "$($ad.InterfaceDescription)" | Out-Null
}`

const wolOffScript = `$ErrorActionPreference='SilentlyContinue'
foreach($ad in @(Get-NetAdapter -Physical | ? { $_.PhysicalMediaType -eq '802.3' })){
  Set-NetAdapterPowerManagement -Name $ad.Name -WakeOnMagicPacket Disabled -NoRestart
  powercfg /devicedisablewake "$($ad.InterfaceDescription)" | Out-Null
}`

func wolSet(on bool) error {
	s := wolOffScript
	if on {
		s = wolOnScript
	}
	_, err := runOut(psArgs(s))
	if err != nil {
		return err
	}
	if on && !wolState() {
		return errors.New("je netwerkkaart ondersteunt dit niet, of er is geen kabel aangesloten")
	}
	return nil
}
