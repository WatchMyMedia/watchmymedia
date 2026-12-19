package worker

import (
	"context"
	"fmt"
	"net/netip"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Finding servers with Windows' own DNS-SD: DnsServiceBrowse hands over the
// servers' announcements a few records at a time, on its own threads, and
// DnsServiceResolve fills in one whose address didn't come with them.

var (
	dnsapi                  = windows.NewLazySystemDLL("dnsapi.dll")
	dnsServiceBrowse        = dnsapi.NewProc("DnsServiceBrowse")
	dnsServiceBrowseCancel  = dnsapi.NewProc("DnsServiceBrowseCancel")
	dnsServiceResolve       = dnsapi.NewProc("DnsServiceResolve")
	dnsServiceResolveCancel = dnsapi.NewProc("DnsServiceResolveCancel")
	dnsServiceFreeInstance  = dnsapi.NewProc("DnsServiceFreeInstance")
)

const dnsRequestPending = 9506 // DNS_REQUEST_PENDING

// serviceRequest is DNS_SERVICE_BROWSE_REQUEST and
// DNS_SERVICE_RESOLVE_REQUEST, which share one layout.
type serviceRequest struct {
	Version        uint32
	InterfaceIndex uint32
	QueryName      *uint16
	Callback       uintptr
	Context        uintptr
}

// serviceCancel is DNS_SERVICE_CANCEL.
type serviceCancel struct{ reserved uintptr }

// serviceInstance is DNS_SERVICE_INSTANCE.
type serviceInstance struct {
	InstanceName   *uint16
	HostName       *uint16
	IP4            *[4]byte
	IP6            *[16]byte
	Port           uint16
	Priority       uint16
	Weight         uint16
	PropertyCount  uint32
	Keys           **uint16
	Values         **uint16
	InterfaceIndex uint32
}

type browser struct {
	mu        sync.Mutex
	found     Found
	notify    func([]Server)
	resolving map[string]*resolve
	done      bool
}

type resolve struct {
	b      *browser
	name   *uint16
	req    *serviceRequest
	cancel *serviceCancel
}

var (
	contexts sync.Map // uintptr → *browser or *resolve
	nextID   uintptr
	nextIDMu sync.Mutex
	// Windows calls back through these, made once: a process may make
	// only so many.
	callbacks             sync.Once
	browsedCB, resolvedCB uintptr
)

func register(v any) uintptr {
	nextIDMu.Lock()
	nextID++
	id := nextID
	nextIDMu.Unlock()
	contexts.Store(id, v)
	return id
}

// Browse finds servers on the network until ctx ends, calling found with
// the list each time it changes, from Windows' threads.
func Browse(ctx context.Context, found func([]Server)) error {
	if err := dnsServiceBrowse.Find(); err != nil {
		return err
	}
	callbacks.Do(func() { browsedCB, resolvedCB = syscall.NewCallback(browsed), syscall.NewCallback(resolved) })
	b := &browser{notify: found, resolving: map[string]*resolve{}}
	id := register(b)
	defer contexts.Delete(id)
	name, err := windows.UTF16PtrFromString(ServiceType)
	if err != nil {
		return err
	}
	req := &serviceRequest{Version: 1, QueryName: name, Callback: browsedCB, Context: id}
	cancel := &serviceCancel{}
	if r, _, _ := dnsServiceBrowse.Call(uintptr(unsafe.Pointer(req)), uintptr(unsafe.Pointer(cancel))); r != dnsRequestPending {
		return fmt.Errorf("DnsServiceBrowse: error %d", r)
	}
	<-ctx.Done()
	dnsServiceBrowseCancel.Call(uintptr(unsafe.Pointer(cancel)))
	b.mu.Lock()
	b.done = true
	pending := b.resolving
	b.resolving = nil
	b.mu.Unlock()
	for _, r := range pending {
		// Only those whose answer hasn't come: the callback takes its context.
		if _, running := contexts.LoadAndDelete(r.req.Context); running {
			dnsServiceResolveCancel.Call(uintptr(unsafe.Pointer(r.cancel)))
		}
	}
	runtime.KeepAlive(req)
	runtime.KeepAlive(name)
	return nil
}

// browsed is DnsServiceBrowse's callback.
func browsed(status uint32, id uintptr, records *windows.DNSRecord) uintptr {
	if records == nil {
		return 0
	}
	list := readRecords(records)
	windows.DnsRecordListFree(records, 1) // DnsFreeRecordList
	if v, ok := contexts.Load(id); ok && status == 0 {
		v.(*browser).add(list)
	}
	return 0
}

func readRecords(r *windows.DNSRecord) []Record {
	var out []Record
	for ; r != nil; r = r.Next {
		rec := Record{Name: windows.UTF16PtrToString(r.Name), Type: r.Type}
		data := unsafe.Pointer(&r.Data[0])
		switch r.Type {
		case TypePTR:
			rec.Target = windows.UTF16PtrToString((*windows.DNSPTRData)(data).Host)
		case TypeSRV:
			srv := (*windows.DNSSRVData)(data)
			rec.Target, rec.Port = windows.UTF16PtrToString(srv.Target), srv.Port
		case TypeTXT:
			txt := (*windows.DNSTXTData)(data)
			for _, s := range unsafe.Slice(&txt.StringArray[0], int(txt.StringCount)) {
				rec.Text = append(rec.Text, windows.UTF16PtrToString(s))
			}
		case TypeA:
			rec.Addr = netip.AddrFrom4(*(*[4]byte)(data))
		case TypeAAAA:
			rec.Addr = netip.AddrFrom16(*(*[16]byte)(data))
		default:
			continue
		}
		out = append(out, rec)
	}
	return out
}

func (b *browser) add(list []Record) {
	b.mu.Lock()
	if b.done || !b.found.Add(list) {
		b.mu.Unlock()
		return
	}
	servers := b.found.Servers()
	var start []*resolve
	for _, name := range b.found.Unresolved() {
		if _, ok := b.resolving[name]; ok {
			continue
		}
		r := &resolve{b: b, req: &serviceRequest{Version: 1, Callback: resolvedCB}, cancel: &serviceCancel{}}
		r.name, _ = windows.UTF16PtrFromString(name)
		r.req.QueryName, r.req.Context = r.name, register(r)
		b.resolving[name] = r
		start = append(start, r)
	}
	b.mu.Unlock()
	for _, r := range start {
		if res, _, _ := dnsServiceResolve.Call(uintptr(unsafe.Pointer(r.req)), uintptr(unsafe.Pointer(r.cancel))); res != dnsRequestPending {
			contexts.Delete(r.req.Context)
		}
	}
	b.notify(servers)
}

// resolved is DnsServiceResolve's callback.
func resolved(status uint32, id uintptr, inst *serviceInstance) uintptr {
	v, ok := contexts.LoadAndDelete(id)
	if inst == nil {
		return 0
	}
	defer dnsServiceFreeInstance.Call(uintptr(unsafe.Pointer(inst)))
	if !ok || status != 0 {
		return 0
	}
	name := windows.UTF16PtrToString(inst.InstanceName)
	host := windows.UTF16PtrToString(inst.HostName)
	list := []Record{{Name: name, Type: TypeSRV, Target: host, Port: inst.Port}}
	if inst.IP4 != nil {
		list = append(list, Record{Name: host, Type: TypeA, Addr: netip.AddrFrom4(*inst.IP4)})
	}
	if inst.IP6 != nil {
		list = append(list, Record{Name: host, Type: TypeAAAA, Addr: netip.AddrFrom16(*inst.IP6)})
	}
	if n := int(inst.PropertyCount); n > 0 && inst.Keys != nil && inst.Values != nil {
		txt := Record{Name: name, Type: TypeTXT}
		keys, values := unsafe.Slice(inst.Keys, n), unsafe.Slice(inst.Values, n)
		for i := range n {
			txt.Text = append(txt.Text, windows.UTF16PtrToString(keys[i])+"="+windows.UTF16PtrToString(values[i]))
		}
		list = append(list, txt)
	}
	r := v.(*resolve)
	r.b.add(list)
	return 0
}
