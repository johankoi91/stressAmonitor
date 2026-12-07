Local copy of the supplied Agora Golang Server SDK 2.6.6 RTC bindings.
The console adds instance-scoped Service ownership and a process-wide callback
routing registry to compare one Service per process with multiple Services.
The original supplied SDK directory remains the reference copy.
Native headers and libraries come from the exact SDK URL in deploy/fetch-agora-sdk.sh.

The instance-scoped SetLocalAccessPoint method applies LocalAccessPointConfiguration
and AdvancedConfig.LogUploadServerInfo to the worker-owned Service handle.
It is called after the first Connection is created and before Connect; the legacy
package-level function uses a different global Service and cannot be used here.
