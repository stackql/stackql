using System.IO.Compression;
using StackQL.Mcp;
using Xunit;

namespace StackQL.Mcp.Tests;

public class BinaryResolverTests
{
    [Theory]
    [InlineData("../evil")]
    [InlineData("server/../../evil")]
    [InlineData("server/..")]
    public async Task ResolveAsync_EntryNotUnderCacheDir_Throws(string entryName)
    {
        // No such version is cached, so the bundle is always extracted.
        var pins = Pins.Load() with { Version = $"0.0.0-test-{Guid.NewGuid():N}" };
        var versionDir = Directory.GetParent(Platform.BinCacheDir(pins.Version, Platform.CurrentKey()))!.FullName;
        var bundle = Path.GetTempFileName();
        try
        {
            using (var zip = new ZipArchive(File.Create(bundle), ZipArchiveMode.Create))
            {
                zip.CreateEntry(entryName);
            }

            using var http = new HttpClient();
            var ex = await Assert.ThrowsAsync<InvalidOperationException>(
                () => new BinaryResolver(pins, http).ResolveAsync(null, bundle, CancellationToken.None));
            Assert.Contains("escapes the extraction directory", ex.Message);
            Assert.Empty(Directory.EnumerateFileSystemEntries(versionDir));
        }
        finally
        {
            File.Delete(bundle);
            if (Directory.Exists(versionDir))
            {
                Directory.Delete(versionDir, recursive: true);
            }
        }
    }
}
