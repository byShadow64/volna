using System;
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Threading.Tasks;

namespace Volna
{
    internal sealed partial class Desktop
    {
        private Task<bool> activityScan;

        // Only consult the local counters and Core Audio session states
        // immediately before a disruptive automatic comparison. No audio
        // stream is opened, no process names or recording data are read.
        private static bool SafeToInterrupt(int shell, bool recording, double download, double upload) =>
            shell != 2 && shell != 3 && shell != 4 && !recording &&
            download >= 0 && download < 512 * 1024 && upload >= 0 && upload < 128 * 1024;

        [DllImport("shell32.dll", ExactSpelling = true)]
        private static extern int SHQueryUserNotificationState(out int state);

        private static async Task<bool> CheckActivity()
        {
            try
            {
                var before = ReadTraffic();
                await Task.Delay(900).ConfigureAwait(false);
                var after = ReadTraffic();
                double seconds = (after.Time - before.Time) / (double)Stopwatch.Frequency;
                double down = TrafficHistory.Rate(before.Link, after.Link, before.In, after.In, seconds);
                double up = TrafficHistory.Rate(before.Link, after.Link, before.Out, after.Out, seconds);
                // QUNS_BUSY, QUNS_RUNNING_D3D_FULL_SCREEN, QUNS_PRESENTATION_MODE.
                return SHQueryUserNotificationState(out int shell) >= 0 &&
                    SafeToInterrupt(shell, RecordingActive(), down, up);
            }
            catch (Exception) { return false; } // Missing or invalidated devices: defer.
        }

        // COM vtable prefixes from mmdeviceapi.h and audiopolicy.h. Only
        // access active capture endpoints, including non-default microphones.
        [ComImport, Guid("A95664D2-9614-4F35-A746-DE8DB63617E6"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        private interface IAudioDevices
        {
            void EnumAudioEndpoints(int flow, uint mask, out IDeviceSet devices);
        }
        [ComImport, Guid("0BD7A1BE-7A1A-44DB-8397-CC5392387B5E"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        private interface IDeviceSet
        {
            void GetCount(out int count);
            void Item(int index, out IAudioDevice device);
        }
        [ComImport, Guid("D666063F-1587-4E43-81F1-B948E807363F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        private interface IAudioDevice
        {
            void Activate(ref Guid iid, uint context, IntPtr parameters, [MarshalAs(UnmanagedType.IUnknown)] out object manager);
        }
        [ComImport, Guid("77AA99A0-1BD6-484F-8BC7-2C654C9A9B6F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        private interface ISessionManager
        {
            void SkipAudioSessionControl();
            void SkipSimpleAudioVolume();
            void GetSessionEnumerator(out IAudioSessions sessions);
        }
        [ComImport, Guid("E2F5BB11-0570-40CA-ACDD-3AA01277DEE8"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        private interface IAudioSessions
        {
            void GetCount(out int count);
            void GetSession(int index, out ISessionControl session);
        }
        [ComImport, Guid("F4B1A599-7266-4319-A8CA-E70ACB11E8CD"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        private interface ISessionControl
        {
            void GetState(out int state);
        }

        private static bool RecordingActive()
        {
            var clsid = new Guid("BCDE0395-E52F-467C-8E3D-C4579291692E");
            var manager = typeof(ISessionManager).GUID;
            var enumerator = (IAudioDevices)Activator.CreateInstance(Type.GetTypeFromCLSID(clsid));
            IDeviceSet devices = null;
            try
            {
                enumerator.EnumAudioEndpoints(1, 1, out devices); // eCapture, DEVICE_STATE_ACTIVE
                devices.GetCount(out int count);
                for (int i = 0; i < count; ++i)
                {
                    devices.Item(i, out var device);
                    object audio = null;
                    IAudioSessions sessions = null;
                    try
                    {
                        device.Activate(ref manager, 23, IntPtr.Zero, out audio); // CLSCTX_ALL
                        ((ISessionManager)audio).GetSessionEnumerator(out sessions);
                        sessions.GetCount(out int total);
                        for (int j = 0; j < total; ++j)
                        {
                            sessions.GetSession(j, out var session);
                            try
                            {
                                session.GetState(out int state);
                                if (state == 1) return true; // AudioSessionStateActive
                            }
                            finally { Marshal.ReleaseComObject(session); }
                        }
                    }
                    finally
                    {
                        if (sessions != null) Marshal.ReleaseComObject(sessions);
                        if (audio != null) Marshal.ReleaseComObject(audio);
                        Marshal.ReleaseComObject(device);
                    }
                }
                return false;
            }
            finally
            {
                if (devices != null) Marshal.ReleaseComObject(devices);
                Marshal.ReleaseComObject(enumerator);
            }
        }
    }
}
