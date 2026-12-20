import Darwin
import Foundation

/// What answers on a loopback control address: the process of this user
/// that listens on its port. macOS shows a user only their own processes'
/// sockets, so a port another user took after the program ended (its
/// control.json left behind) has no listener here, and the app sends it no
/// token and believes no status from it.
enum ControlListener {
    /// The process of this user listening on TCP `port`; nil when none is.
    static func pid(listeningOn port: Int) -> pid_t? {
        var pids = [pid_t](repeating: 0, count: 8192)
        let size = proc_listpids(UInt32(PROC_UID_ONLY), UInt32(getuid()), &pids, Int32(pids.count * MemoryLayout<pid_t>.size))
        guard size > 0 else { return nil }
        for pid in pids.prefix(Int(size) / MemoryLayout<pid_t>.size) where pid > 0 && listens(pid, on: port) {
            return pid
        }
        return nil
    }

    private static func listens(_ pid: pid_t, on port: Int) -> Bool {
        let bytes = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, nil, 0)
        guard bytes > 0 else { return false }
        var fds = [proc_fdinfo](repeating: proc_fdinfo(), count: Int(bytes) / MemoryLayout<proc_fdinfo>.size + 16)
        let got = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, &fds, Int32(fds.count * MemoryLayout<proc_fdinfo>.size))
        guard got > 0 else { return false }
        for fd in fds.prefix(Int(got) / MemoryLayout<proc_fdinfo>.size) where fd.proc_fdtype == PROX_FDTYPE_SOCKET {
            var info = socket_fdinfo()
            let read = proc_pidfdinfo(pid, fd.proc_fd, PROC_PIDFDSOCKETINFO, &info, Int32(MemoryLayout<socket_fdinfo>.size))
            guard read == MemoryLayout<socket_fdinfo>.size, info.psi.soi_kind == SOCKINFO_TCP else { continue }
            let tcp = info.psi.soi_proto.pri_tcp
            let local = Int(UInt16(bigEndian: UInt16(truncatingIfNeeded: tcp.tcpsi_ini.insi_lport)))
            if local == port, tcp.tcpsi_state == TSI_S_LISTEN { return true }
        }
        return false
    }

    /// The file `pid` runs, with links resolved.
    static func path(of pid: pid_t) -> String? {
        var buffer = [CChar](repeating: 0, count: Int(MAXPATHLEN) * 4)
        guard proc_pidpath(pid, &buffer, UInt32(buffer.count)) > 0 else { return nil }
        return URL(fileURLWithPath: String(cString: buffer)).resolvingSymlinksInPath().path
    }

    /// Whether `program` answers on `file`'s address: its own process
    /// listens on the port, and runs that file.
    static func answers(_ file: WorkerControlFile, program: URL,
                        listener: (Int) -> pid_t? = pid(listeningOn:), path: (pid_t) -> String? = path(of:)) -> Bool {
        guard let port = file.baseURL?.port, let pid = listener(port), let running = path(pid) else { return false }
        return running == program.resolvingSymlinksInPath().path
    }
}
