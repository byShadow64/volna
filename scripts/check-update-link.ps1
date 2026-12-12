# Exercise the packaged IPC implementation inside this process. No updater,
# external process, download or change to the installed files is needed.
function Test-UpdateLink([Reflection.Assembly]$Assembly) {
    $ErrorActionPreference = 'Stop'
    if (-not ('VolnaUpdateLinkCheck' -as [type])) {
        Add-Type -TypeDefinition @'
using System;
using System.Diagnostics;
using System.IO;
using System.Reflection;
using System.Threading.Tasks;

public static class VolnaUpdateLinkCheck
{
    private static object Call(Type type, object target, string name, object value)
    {
        try { return type.GetMethod(name).Invoke(target, new object[] { value }); }
        catch (TargetInvocationException ex) { throw ex.InnerException; }
    }

    private static void RejectInvalidNames(Type type)
    {
        string nonce = Guid.NewGuid().ToString("N");
        foreach (string value in new string[] {
            null, "", nonce.Substring(1), nonce + "0", "A" + nonce.Substring(1),
            "g" + nonce.Substring(1), nonce + "\n", " " + nonce, nonce + " --update",
            "dir\\" + nonce.Substring(4)
        })
        {
            try { using ((IDisposable)Call(type, null, "Listen", value)) { } }
            catch (ArgumentException) { continue; }
            catch (InvalidDataException) { continue; }
            throw new Exception("Listen accepted an invalid update nonce.");
        }
    }

    private static void CheckPair(Type type, string test)
    {
        string nonce = Guid.NewGuid().ToString("N");
        // Listen waits for Connect. Use a worker with no dependency on the
        // PowerShell runspace or the WPF dispatcher.
        var listening = Task.Factory.StartNew(
            () => (IDisposable)Call(type, null, "Listen", nonce), TaskCreationOptions.LongRunning);
        using (var client = (IDisposable)Call(type, null, "Connect", nonce))
        {
            if (Task.WaitAny(new Task[] { listening }, 5000) < 0)
                throw new TimeoutException("Listen did not complete after Connect.");
            using (var server = listening.GetAwaiter().GetResult())
            {
                if (test == "timeout")
                {
                    var clock = Stopwatch.StartNew();
                    try { Call(type, client, "Receive", 200); }
                    catch (TimeoutException)
                    {
                        if (clock.ElapsedMilliseconds < 100 || clock.ElapsedMilliseconds > 3000)
                            throw new Exception("Receive did not honor its timeout.");
                        return;
                    }
                    throw new Exception("An idle pipe produced a status.");
                }
                Call(type, client, "Send", (byte)1);
                if ((byte)Call(type, server, "Receive", 2000) != 1)
                    throw new Exception("The first update status was lost.");
                if (test == "exchange")
                {
                    Call(type, server, "Send", (byte)2);
                    if ((byte)Call(type, client, "Receive", 2000) != 2)
                        throw new Exception("The update acknowledgement was lost.");
                    return;
                }
            }
            // The other end closed after receiving 1 but before sending 2.
            try { Call(type, client, "Receive", 2000); }
            catch (IOException) { return; }
            throw new Exception("A disconnect was accepted as an acknowledgement.");
        }
    }

    public static void Run(Type type)
    {
        // Bound the entire suite, including Connect, Send and invalid inputs.
        var test = Task.Factory.StartNew(() => {
            RejectInvalidNames(type);
            CheckPair(type, "exchange");
            CheckPair(type, "timeout");
            CheckPair(type, "disconnect");
        }, TaskCreationOptions.LongRunning);
        if (Task.WaitAny(new Task[] { test }, 20000) < 0)
            throw new TimeoutException("The update IPC checks exceeded 20 seconds.");
        test.GetAwaiter().GetResult();
    }
}
'@
    }
    [VolnaUpdateLinkCheck]::Run($Assembly.GetType('Volna.UpdateLink', $true))
    Write-Host 'Update IPC exchange, nonce validation, timeout and disconnect passed.'
}
