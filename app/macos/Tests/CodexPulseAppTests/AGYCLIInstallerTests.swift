import CodexPulseAppSupport
import CryptoKit
import Foundation

private enum InstallTestFailure: Error { case mismatch(String) }
private func requireInstall(_ condition: Bool, _ detail: String) throws {
    if !condition { throw InstallTestFailure.mismatch(detail) }
}

@MainActor
func testAGYCLIInstaller() async throws {
    typealias Installer = AGYCLIInstaller
    let files = FileManager.default
    let home = files.temporaryDirectory.appending(path: UUID().uuidString, directoryHint: .isDirectory)
    let bin = home.appending(path: ".local/bin")
    let target = bin.appending(path: "agy")
    try files.createDirectory(at: bin, withIntermediateDirectories: true)
    defer { try? files.removeItem(at: home) }
    let installer = Installer(home: home, otherLocations: [])
    let setup = AGYCLISetup(installer: installer)
    try requireInstall(setup.state == .missing, "An isolated home must not detect a system installation")
    try requireInstall(AppLocalization.chineseSimplified.text("agy.cli.missing").contains("目前不支持")
        && AppLocalization.englishUS.text("agy.cli.missing").contains("CLI"), "Missing CLI needs localized guidance")

    let candidate = home.appending(path: "antigravity")
    let fixture = Data("unsigned test fixture".utf8)
    try fixture.write(to: candidate)
    let hash = SHA512.hash(data: fixture).map { String(format: "%02x", $0) }.joined()
    func manifest(_ url: String, for platform: Installer.Platform) throws -> Installer.Manifest {
        let data = try JSONEncoder().encode(["url": url, "sha512": hash])
        return try Installer.Manifest.decode(data, platform: platform)
    }
    let bucket = "https://storage.googleapis.com/antigravity-public/antigravity-cli/1.5.30-123"
    let arm = bucket + "/darwin-arm/cli_mac_arm64.tar.gz"
    let intel = bucket + "/darwin-x64/cli_mac_x64.tar.gz"
    let release = try manifest(arm, for: .arm64)
    try release.verify(candidate)
    try manifest(intel, for: .intel).verify(candidate)
    for untrusted in [
        arm.replacingOccurrences(of: "https:", with: "http:"),
        arm.replacingOccurrences(of: "googleapis.com", with: "googleapis.com.example.org"),
        arm.replacingOccurrences(of: "antigravity-public", with: "other-bucket"),
        intel,
    ] {
        try requireInstall((try? manifest(untrusted, for: .arm64)) == nil, "Only the expected Google archive is trusted")
    }
    try Data("tampered".utf8).write(to: candidate)
    do {
        try release.verify(candidate)
        throw InstallTestFailure.mismatch("An altered payload must fail verification")
    } catch Installer.Failure.verification {}

    let archive = home.appending(path: "fixture.tar.gz")
    let tar = Process()
    tar.executableURL = URL(filePath: "/usr/bin/tar")
    tar.arguments = ["-czf", archive.path, "-C", home.path, "antigravity"]
    try tar.run()
    tar.waitUntilExit()
    try requireInstall(tar.terminationStatus == 0, "Could not create the synthetic fixture")
    do {
        try installer.unpackAndInstall(archive)
        throw InstallTestFailure.mismatch("An unsigned binary must not be installed")
    } catch Installer.Failure.verification {}
    try requireInstall(try files.contentsOfDirectory(atPath: bin.path).isEmpty, "Rejected downloads must leave no files")

    try fixture.write(to: target)
    await setup.install()
    try requireInstall(setup.state == .failed(.destination), "An existing non-executable must block installation")
    do {
        try Installer.publish(candidate, to: target)
        throw InstallTestFailure.mismatch("An install race must not overwrite the destination")
    } catch Installer.Failure.destination {}
    try files.setAttributes([.posixPermissions: 0o700], ofItemAtPath: target.path)
    setup.check()
    try requireInstall(setup.state == .installed("~/.local/bin/agy login"), "Detect an external install without using PATH")
    await setup.install()
    try requireInstall(try Data(contentsOf: target) == fixture, "An existing CLI must remain intact")
    try files.removeItem(at: target)
    setup.check()
    try requireInstall(setup.state == .missing, "Allow reinstallation after removal")
}
