# internal/vhdx

Converts raw disk images to VHDX, and creates the differencing disk that each Windows slot boots from. `vhdx.go` calls Windows APIs, so it compiles only for Windows. `reader.go` and `parentlocator.go` parse VHDX files on any host.

Comments in `vhdx.go` explain the undocumented Windows behavior it depends on. The unit tests use a fake backend, so they can't catch a wrong disk size, a wrong file extension, or a missing permission. After you change `Convert` or `CreateDifferencing`, boot a guest on a real Windows host.

Hyper-V always writes a `parent_linkage2` entry in a differencing disk, and fills it with zeros. Code that finds a parent by its ID must skip that entry.

## Regenerating the test files

`testdata/` contains two disks that Windows created. They're compressed because they're almost entirely zeros. You need an elevated prompt on a Windows host with Hyper-V.

1. Create `fixed-min.vhdx`. In `vhdx.go`, temporarily set `blockSize` to 1 MiB, the smallest size the format allows. Then write a temporary test that calls `Convert` on a 3 MiB file of zeros. Windows rejects anything smaller.
2. Create its child in the same folder. Keep the name `fixed-min.vhdx` for the parent, because Windows stores that name in the child and `TestParentLocator_RealFixture` looks for it.

   ```powershell
   New-VHD -Path C:\fixtures\differencing-min.vhdx -Differencing -ParentPath C:\fixtures\fixed-min.vhdx
   ```

3. Compress both files. `-n` leaves out the file name and timestamp, so compressing the same disk again produces an identical file.

   ```sh
   gzip -9 -n -c fixed-min.vhdx > internal/vhdx/testdata/fixed-min.vhdx.gz
   gzip -9 -n -c differencing-min.vhdx > internal/vhdx/testdata/differencing-min.vhdx.gz
   ```
