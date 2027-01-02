# internal/vhdx

Converts raw disk images to VHDX, and creates the differencing disk that each Windows slot boots from. `vhdx.go` calls Windows APIs, so it compiles only for Windows. `reader.go` parses VHDX files on any host.

Comments in `vhdx.go` explain the undocumented Windows behavior it depends on. The unit tests use a fake backend, so they can't catch a wrong disk size, a wrong file extension, or a missing permission. After you change `Convert` or `CreateDifferencing`, boot a guest on a real Windows host.

## Regenerating the test file

`testdata/` contains a gzipped disk that Windows created. We compress the disk because it's almost entirely zeros. To regenerate it, you need an elevated prompt on a Windows host with Hyper-V.

1. Create `fixed-min.vhdx`. In `vhdx.go`, temporarily set `blockSize` to 1 MiB, the smallest size the format allows. Then write a temporary test that calls `Convert` on a 3 MiB file of zeros. Windows rejects anything smaller.
2. Compress the file. `-n` leaves out the file name and timestamp, so compressing the same disk again produces an identical file.

   ```sh
   gzip -9 -n -c fixed-min.vhdx > internal/vhdx/testdata/fixed-min.vhdx.gz
   ```
