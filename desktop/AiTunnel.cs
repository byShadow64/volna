using Microsoft.Win32.SafeHandles;
using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.Globalization;
using System.IO;
using System.Net;
using System.Net.Sockets;
using System.Runtime.InteropServices;
using System.Text;
using System.Text.RegularExpressions;

namespace Volna
{
    internal sealed class AiTunnel : IDisposable
    {
        private static string Executable => Path.Combine(Environment.SystemDirectory, "OpenSSH", "ssh.exe");
        private readonly object gate = new object();
        private readonly SafeWaitHandle job, process;
        private readonly int pid;

        private AiTunnel(SafeWaitHandle job, SafeWaitHandle process, int pid)
        {
            this.job = job;
            this.process = process;
            this.pid = pid;
        }

        public static bool Available => Environment.Is64BitProcess && AiBrowser.StandardUser() && File.Exists(Executable);

        public static bool Valid(string host, string login, int port)
        {
            if (port < 1 || port > 65535 || String.IsNullOrEmpty(login) || login.Length > 64 ||
                !Regex.IsMatch(login, @"\A[A-Za-z0-9_][A-Za-z0-9_.-]*\z") ||
                String.IsNullOrEmpty(host) || host.Length > 253 || !Regex.IsMatch(host, @"\A[A-Za-z0-9.:-]+\z"))
                return false;
            if (IPAddress.TryParse(host, out var address))
            {
                if (address.AddressFamily == AddressFamily.InterNetworkV6)
                    return !address.Equals(IPAddress.IPv6Any) && !address.IsIPv6Multicast;
                // Reject legacy octal, hex and shortened IPv4 spellings.
                return address.ToString() == host && !address.Equals(IPAddress.Any) && !address.Equals(IPAddress.Broadcast);
            }
            if (host.Contains(":") || !Regex.IsMatch(host, "[A-Za-z]")) return false;
            foreach (string part in host.Split('.'))
                if (part.Length == 0 || part.Length > 63 || part[0] == '-' || part[part.Length-1] == '-') return false;
            return true;
        }

        private static string Arguments(string host, string login, int port)
        {
            if (!Valid(host, login, port)) throw new ArgumentException();
            return "-F none -N -T -a -x -o ExitOnForwardFailure=yes -o ServerAliveInterval=20 -o ServerAliveCountMax=3 " +
                "-o StrictHostKeyChecking=ask -D 127.0.0.1:" + AiBrowser.Port.ToString(CultureInfo.InvariantCulture) +
                " -p " + port.ToString(CultureInfo.InvariantCulture) + " -l " + login + " " + host;
        }

        // The system client owns its console, credentials and known_hosts.
        // Leave out DISPLAY, SSH_ASKPASS and application-specific variables.
        private static byte[] ConsoleEnvironment()
        {
            var vars = new SortedDictionary<string,string>(StringComparer.OrdinalIgnoreCase);
            foreach (string name in new[] { "SystemRoot", "SystemDrive", "USERPROFILE", "USERNAME", "USERDOMAIN",
                "HOMEDRIVE", "HOMEPATH", "ProgramData", "LOCALAPPDATA", "APPDATA", "TEMP", "TMP", "WINDIR" })
            {
                string value = Environment.GetEnvironmentVariable(name);
                if (!String.IsNullOrEmpty(value)) vars[name] = value;
            }
            vars["PATH"] = Environment.SystemDirectory;
            vars["SSH_ASKPASS_REQUIRE"] = "never";
            var block = new StringBuilder();
            foreach (var item in vars) block.Append(item.Key).Append('=').Append(item.Value).Append('\0');
            return Encoding.Unicode.GetBytes(block.Append('\0').ToString());
        }

        public static AiTunnel Start(string host, string login, int port)
        {
            string args = Arguments(host, login, port);
            if (!Available || ListenerOwner(AiBrowser.Port) != 0) throw new InvalidOperationException();
            var job = CreateJobObject(IntPtr.Zero, null);
            try
            {
                const uint killOnClose = 0x2000;
                var limits = new JobLimits { LimitFlags = killOnClose };
                if (job.IsInvalid || !SetInformationJobObject(job, 9, ref limits, Marshal.SizeOf<JobLimits>()))
                    throw new Win32Exception(Marshal.GetLastWin32Error());

                // Assign the child before executing its first instruction. It
                // cannot open a listener without a parent-owned lifetime.
                const uint suspended = 4, newConsole = 0x10, unicodeEnvironment = 0x400;
                string exe = Executable;
                var command = new StringBuilder("\"" + exe + "\" " + args);
                var startup = new StartupInfo { Size = Marshal.SizeOf<StartupInfo>() };
                if (!CreateProcess(exe, command, IntPtr.Zero, IntPtr.Zero, false,
                    suspended | newConsole | unicodeEnvironment, ConsoleEnvironment(),
                    Path.GetDirectoryName(exe), ref startup, out var child))
                    throw new Win32Exception(Marshal.GetLastWin32Error());

                using (var thread = new SafeWaitHandle(child.Thread, true))
                {
                    var process = new SafeWaitHandle(child.Process, true);
                    if (!AssignProcessToJobObject(job, process) || ResumeThread(thread) == UInt32.MaxValue)
                    {
                        int code = Marshal.GetLastWin32Error();
                        TerminateProcess(process, 1);
                        process.Dispose();
                        throw new Win32Exception(code);
                    }
                    return new AiTunnel(job, process, child.Pid);
                }
            }
            catch { job.Dispose(); throw; }
        }

        private bool Running => !process.IsClosed && WaitForSingleObject(process, 0) == 0x102;
        public bool Exited { get { lock (gate) return !Running; } }
        public bool Ready { get { lock (gate) return Running && ListenerOwner(AiBrowser.Port) == pid && Running; } }

        public void Dispose()
        {
            lock (gate)
            {
                if (process.IsClosed) return;
                // Closing our sole job handle also handles an abrupt app exit.
                // Never terminate a process found by port number or PID.
                job.Dispose();
                WaitForSingleObject(process, 250);
                process.Dispose();
            }
        }

        // MIB_TCPTABLE_OWNER_PID contains a DWORD count and 24-byte IPv4 rows.
        // Return zero for a free endpoint and -1 for ambiguous or unavailable data.
        private static int ListenerOwner(int port)
        {
            const int afInet = 2, ownerPidListener = 3, insufficientBuffer = 122;
            const int rowSize = 24, loopback = 0x0100007f, listen = 2;
            var rows = new byte[4096];
            for (int attempt = 0; attempt < 3; attempt++)
            {
                int size = rows.Length;
                int status = GetExtendedTcpTable(rows, ref size, false, afInet, ownerPidListener, 0);
                if (status == insufficientBuffer && size > rows.Length && size <= 4 * 1024 * 1024)
                {
                    rows = new byte[size];
                    continue;
                }
                if (status != 0 || size < 4 || size > rows.Length) return -1;
                int count = BitConverter.ToInt32(rows, 0);
                if (count < 0 || count > (size - 4) / rowSize) return -1;
                int owner = 0;
                for (int i = 0; i < count; i++)
                {
                    int offset = 4 + rowSize * i;
                    if (BitConverter.ToInt32(rows, offset) != listen ||
                        (rows[offset+8] * 256 + rows[offset+9]) != port) continue;
                    int ip = BitConverter.ToInt32(rows, offset+4);
                    if (ip == 0) return -1;
                    if (ip != loopback) continue;
                    if (owner != 0) return -1;
                    owner = BitConverter.ToInt32(rows, offset+20);
                    if (owner <= 0) return -1;
                }
                return owner;
            }
            return -1;
        }

        [StructLayout(LayoutKind.Sequential)]
        private struct StartupInfo
        {
            public int Size;
            public IntPtr Reserved, Desktop, Title;
            public uint X, Y, Width, Height, Columns, Rows, Attributes, Flags;
            public ushort ShowWindow, ReservedSize;
            public IntPtr ReservedData, Input, Output, Error;
        }

        [StructLayout(LayoutKind.Sequential)]
        private struct ProcessInfo
        {
            public IntPtr Process, Thread;
            public int Pid, Tid;
        }

        [StructLayout(LayoutKind.Sequential)]
        private struct JobLimits
        {
            public long ProcessTime, JobTime;
            public uint LimitFlags;
            public UIntPtr MinWorkingSet, MaxWorkingSet;
            public uint ActiveProcesses;
            public UIntPtr Affinity;
            public uint PriorityClass, SchedulingClass;
            public ulong Reads, Writes, Others, ReadBytes, WrittenBytes, OtherBytes;
            public UIntPtr ProcessMemory, JobMemory, PeakProcessMemory, PeakJobMemory;
        }

        [DefaultDllImportSearchPaths(DllImportSearchPath.System32)]
        [DllImport("iphlpapi.dll", ExactSpelling = true)]
        private static extern int GetExtendedTcpTable([Out] byte[] rows, ref int size, bool sorted, int family, int tableClass, int reserved);
        [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
        private static extern SafeWaitHandle CreateJobObject(IntPtr security, string name);
        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern bool SetInformationJobObject(SafeWaitHandle job, int informationClass, ref JobLimits limits, int size);
        [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
        private static extern bool CreateProcess(string app, StringBuilder command, IntPtr processSecurity, IntPtr threadSecurity,
            bool inheritHandles, uint flags, byte[] environment, string directory, ref StartupInfo startup, out ProcessInfo child);
        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern bool AssignProcessToJobObject(SafeWaitHandle job, SafeWaitHandle process);
        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern uint ResumeThread(SafeWaitHandle thread);
        [DllImport("kernel32.dll")]
        private static extern bool TerminateProcess(SafeWaitHandle process, uint code);
        [DllImport("kernel32.dll")]
        private static extern uint WaitForSingleObject(SafeWaitHandle handle, uint timeout);
    }
}
