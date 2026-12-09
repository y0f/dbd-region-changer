//go:build windows

package firewall

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"syscall"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

// The rules are changed in process through the firewall's COM API. netsh
// reported every failure as a bare exit code 1 and refused paths with forward
// slashes; PowerShell cannot create COM objects where AppLocker or WDAC put it
// in ConstrainedLanguage mode.
type comStore struct{}

// INetFwRule and INetFwPolicy2 values (icftypes.h).
const (
	fwDirOut      = 2
	fwActionBlock = 0
	fwProtocolAny = 256
	fwProfileAll  = 0x7FFFFFFF // every profile, including ones added later
	fwGPOverride  = 1          // NET_FW_MODIFY_STATE_GP_OVERRIDE

	eAccessDenied = 0x80070005
	eNotFound     = 0x80070002 // Rules.Item of a missing name
	eNoEndpoints  = 0x800706D9 // the firewall service is not running
	rpcChanged    = 0x80010106 // COM already initialised in another mode
)

var profileNames = []struct {
	bit  int
	name string
}{{1, "domain"}, {2, "private"}, {4, "public"}}

func (comStore) ready() error {
	return withPolicy(func(policy, _ *ole.IDispatch) error {
		state, err := getInt(policy, "LocalPolicyModifyState")
		if err != nil {
			return describeErr("read firewall policy", err)
		}
		if state == fwGPOverride {
			return errors.New("Group Policy on this PC ignores local firewall rules, so a region lock cannot take effect")
		}
		current, err := getInt(policy, "CurrentProfileTypes")
		if err != nil {
			return describeErr("read network profile", err)
		}
		for _, p := range profileNames {
			if current&p.bit == 0 {
				continue
			}
			v, err := oleutil.GetProperty(policy, "FirewallEnabled", p.bit)
			if err != nil {
				return describeErr("read firewall state", err)
			}
			on, _ := v.Value().(bool)
			v.Clear()
			if !on {
				return fmt.Errorf("Windows Firewall is turned off for the %s network, so a region lock cannot take effect: turn it on in Windows Security", p.name)
			}
		}
		return nil
	})
}

func (comStore) add(name, program string, addrs []string) error {
	return withPolicy(func(_, rules *ole.IDispatch) error {
		unk, err := oleutil.CreateObject("HNetCfg.FWRule")
		if err != nil {
			return describeErr("create firewall rule", err)
		}
		defer unk.Release()
		rule, err := unk.QueryInterface(ole.IID_IDispatch)
		if err != nil {
			return describeErr("create firewall rule", err)
		}
		defer rule.Release()
		for _, p := range []struct {
			name  string
			value any
		}{
			{"Name", name},
			{"ApplicationName", program},
			{"Direction", fwDirOut},
			{"Action", fwActionBlock},
			{"Protocol", fwProtocolAny},
			{"RemoteAddresses", strings.Join(addrs, ",")},
			{"Profiles", fwProfileAll},
			{"Enabled", true},
		} {
			// Each setter is validated as it is made, so a bad value names itself.
			if err := put(rule, p.name, p.value); err != nil {
				return describeErr("set firewall rule "+p.name, err)
			}
		}
		if err := call(rules, "Add", rule); err != nil {
			return describeErr("add firewall rule", err)
		}
		return nil
	})
}

// remove deletes rules until none called name is left: names need not be
// unique, and Remove takes one rule at a time.
func (comStore) remove(name string) error {
	return withPolicy(func(_, rules *ole.IDispatch) error {
		for range 10000 {
			found, err := has(rules, name)
			if err != nil || !found {
				return err
			}
			if err := call(rules, "Remove", name); err != nil {
				return describeErr("remove firewall rule", err)
			}
		}
		return fmt.Errorf("remove firewall rule: %q is still present", name)
	})
}

func (comStore) rename(from, to string) error {
	return withPolicy(func(_, rules *ole.IDispatch) error {
		for range 10000 {
			v, err := oleutil.CallMethod(rules, "Item", from)
			if hresult(err) == eNotFound {
				return nil
			}
			if err != nil {
				return describeErr("rename firewall rule", err)
			}
			rule := v.ToIDispatch()
			err = put(rule, "Name", to)
			v.Clear()
			if err != nil {
				return describeErr("rename firewall rule", err)
			}
		}
		return fmt.Errorf("rename firewall rule: %q is still present", from)
	})
}

// withPolicy runs fn with INetFwPolicy2 and its rule list. COM objects belong
// to the thread that made them, so the goroutine stays on one thread.
func withPolicy(fn func(policy, rules *ole.IDispatch) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err == nil || hresult(err) == 1 {
		// S_OK and S_FALSE both need a matching uninitialise.
		defer ole.CoUninitialize()
	} else if hresult(err) != rpcChanged {
		return describeErr("start COM", err)
	}
	unk, err := oleutil.CreateObject("HNetCfg.FwPolicy2")
	if err != nil {
		return describeErr("open Windows Firewall", err)
	}
	defer unk.Release()
	policy, err := unk.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return describeErr("open Windows Firewall", err)
	}
	defer policy.Release()
	v, err := oleutil.GetProperty(policy, "Rules")
	if err != nil {
		return describeErr("open firewall rules", err)
	}
	defer v.Clear()
	rules := v.ToIDispatch()
	if rules == nil {
		return errors.New("open firewall rules: none returned")
	}
	return fn(policy, rules)
}

func has(rules *ole.IDispatch, name string) (bool, error) {
	v, err := oleutil.CallMethod(rules, "Item", name)
	if hresult(err) == eNotFound {
		return false, nil
	}
	if err != nil {
		return false, describeErr("read firewall rule", err)
	}
	v.Clear()
	return true, nil
}

func getInt(d *ole.IDispatch, name string) (int, error) {
	v, err := oleutil.GetProperty(d, name)
	if err != nil {
		return 0, err
	}
	defer v.Clear()
	switch n := v.Value().(type) {
	case int32:
		return int(n), nil
	case int64:
		return int(n), nil
	}
	return 0, fmt.Errorf("%s: unexpected %T", name, v.Value())
}

func put(d *ole.IDispatch, name string, value any) error {
	v, err := oleutil.PutProperty(d, name, value)
	if err == nil {
		v.Clear()
	}
	return err
}

func call(d *ole.IDispatch, name string, args ...any) error {
	v, err := oleutil.CallMethod(d, name, args...)
	if err == nil {
		v.Clear()
	}
	return err
}

// hresult is the status behind err. A failed IDispatch call reports
// DISP_E_EXCEPTION, and the firewall's own code is in its EXCEPINFO.
func hresult(err error) uint32 {
	var oe *ole.OleError
	if !errors.As(err, &oe) {
		return 0
	}
	if ex, ok := oe.SubError().(ole.EXCEPINFO); ok && ex.SCODE() != 0 {
		return ex.SCODE()
	}
	return uint32(oe.Code())
}

func describeErr(what string, err error) error {
	msg := err.Error()
	var oe *ole.OleError
	if errors.As(err, &oe) {
		msg = oe.Description()
		if ex, ok := oe.SubError().(ole.EXCEPINFO); ok {
			msg = ex.Error()
		}
	}
	code := hresult(err)
	// The firewall often leaves the description empty; a Win32 status still
	// has Windows' own text.
	if msg == "" || strings.HasPrefix(msg, "<nil>") || strings.HasPrefix(msg, "Exception occurred") {
		msg = ""
		if code>>16 == 0x8007 {
			msg = syscall.Errno(code & 0xFFFF).Error()
		}
	}
	return describe(what, code, msg)
}
