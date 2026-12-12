using System;
using System.IO;
using System.IO.Pipes;
using System.Security.AccessControl;
using System.Security.Principal;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;

namespace Volna
{
    // One byte in each direction per step. No paths, executable data, URLs
    // or exception text cross the privilege boundary. The desktop is always
    // the client, with impersonation disabled and no remote connections.
    internal sealed class UpdateLink : IDisposable
    {
        private readonly PipeStream pipe;
        private UpdateLink(PipeStream pipe) { this.pipe = pipe; }

        private static string Name(string nonce)
        {
            if (nonce == null || !Regex.IsMatch(nonce, @"\A[a-f0-9]{32}\z"))
                throw new ArgumentException(nameof(nonce));
            return nonce;
        }

        public static UpdateLink Connect(string nonce) => OpenClient("Volna.Update." + Name(nonce));
        public static UpdateLink Listen(string nonce) => OpenServer("Volna.Update." + Name(nonce));
        internal static UpdateLink ConnectAI(string nonce) => OpenClient("Volna.AI." + Name(nonce));
        internal static UpdateLink ListenAI(string nonce) => OpenServer("Volna.AI." + Name(nonce));

        private static UpdateLink OpenClient(string name)
        {
            var client = new NamedPipeClientStream(".", name, PipeDirection.InOut,
                PipeOptions.Asynchronous, TokenImpersonationLevel.Anonymous);
            try
            {
                client.Connect(12000);
                return new UpdateLink(client);
            }
            catch { client.Dispose(); throw; }
        }

        private static UpdateLink OpenServer(string name)
        {
            var acl = new PipeSecurity();
            var remote = new SecurityIdentifier(WellKnownSidType.NetworkSid, null);
            acl.AddAccessRule(new PipeAccessRule(remote, PipeAccessRights.FullControl, AccessControlType.Deny));
            using (var user = WindowsIdentity.GetCurrent())
                acl.AddAccessRule(new PipeAccessRule(user.User, PipeAccessRights.FullControl, AccessControlType.Allow));
            var server = new NamedPipeServerStream(name, PipeDirection.InOut, 1, PipeTransmissionMode.Byte,
                PipeOptions.Asynchronous, 128, 128, acl);
            try
            {
                var pending = server.BeginWaitForConnection(null, null);
                if (!pending.AsyncWaitHandle.WaitOne(15000)) throw new TimeoutException();
                server.EndWaitForConnection(pending);
                return new UpdateLink(server);
            }
            catch { server.Dispose(); throw; }
        }

        public void Send(byte code) => pipe.WriteByte(code);

        // The user can leave a verified package pending for hours. Start one
        // asynchronous read and let EOF invalidate it without polling or
        // blocking a thread. Zero is never a valid command or success code.
        internal async Task<byte> WaitForReplyAsync()
        {
            var buffer = new byte[1];
            try
            {
                return await pipe.ReadAsync(buffer, 0, 1).ConfigureAwait(false) == 1 ? buffer[0] : (byte)0;
            }
            catch (Exception ex) when (ex is IOException || ex is InvalidOperationException ||
                                       ex is OperationCanceledException) { return 0; }
        }

        public byte Receive(int timeoutMs) => Read(timeoutMs, CancellationToken.None);

        internal byte Read(int timeoutMs, CancellationToken cancel)
        {
            var bytes = new byte[1];
            var pending = pipe.BeginRead(bytes, 0, 1, null, null);
            if (WaitHandle.WaitAny(new[] {pending.AsyncWaitHandle, cancel.WaitHandle}, timeoutMs) == WaitHandle.WaitTimeout)
                throw new TimeoutException();
            cancel.ThrowIfCancellationRequested();
            if (pipe.EndRead(pending) != 1) throw new EndOfStreamException();
            return bytes[0];
        }

        public void Dispose() => pipe.Dispose();
    }
}
