# 2026-12-28: the renderer ends itself when it is stuck

A second thread in the renderer's process watches the first and kills the
process after about ten seconds without a sign of life. The restart
policy of the container does the rest.

Docker restarts a container whose process has ended, but only marks one
as unhealthy whose health check fails. Rendering runs on the thread that
would also handle a request to stop, so nothing in that thread can help.

Rejected:

- A container that restarts unhealthy ones. It needs Docker's socket, and
  whoever has that is root on the host.
- A health check that kills the process. One check that is slow on a busy
  host would be enough, and a check has no memory of the ones before.
- Rendering each page in a thread or process that can be ended. It costs
  time and memory on every page, against something that should never
  happen: the limits on notes are there to prevent it.
- `mikao serve` telling the renderer to end. The renderer would not read
  the request.
