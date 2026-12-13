import Combine
import CryptoKit
import Darwin
import Foundation
import Security

// 只处理本机依赖。登录状态、账号与额度仍由 Helper 读取。
package struct AGYCLIInstaller: Sendable {
    package enum Failure: Error {
        case download, verification, destination
    }

    package enum Platform: String {
        case arm64 = "darwin_arm64"
        case intel = "darwin_amd64"

        var manifestURL: URL {
            URL(string: "https://antigravity-cli-auto-updater-974169037036.us-central1.run.app/manifests/\(rawValue).json")!
        }

        var archiveSuffix: String {
            switch self {
            case .arm64: "/darwin-arm/cli_mac_arm64.tar.gz"
            case .intel: "/darwin-x64/cli_mac_x64.tar.gz"
            }
        }

        static var current: Self {
            #if arch(arm64)
            .arm64
            #else
            .intel
            #endif
        }
    }

    package struct Manifest: Decodable {
        let url: URL
        let sha512: String

        package static func decode(_ data: Data, platform: Platform) throws -> Self {
            guard let value = try? JSONDecoder().decode(Self.self, from: data),
                  value.url.scheme == "https", value.url.host == "storage.googleapis.com",
                  value.url.port == nil, value.url.user == nil, value.url.password == nil,
                  value.url.standardized.path.hasPrefix("/antigravity-public/antigravity-cli/"),
                  value.url.path.hasSuffix(platform.archiveSuffix),
                  value.sha512.utf8.count == 128, value.sha512.allSatisfy(\.isHexDigit)
            else { throw Failure.verification }
            return value
        }

        package func verify(_ archive: URL) throws {
            let file = try FileHandle(forReadingFrom: archive)
            defer { try? file.close() }
            var digest = SHA512()
            while let chunk = try file.read(upToCount: 1 << 20), !chunk.isEmpty {
                digest.update(data: chunk)
            }
            let actual = digest.finalize().map { String(format: "%02x", $0) }.joined()
            guard actual == sha512.lowercased() else { throw Failure.verification }
        }
    }

    private let destination: URL
    private let otherLocations: [URL]

    package init(
        home: URL = FileManager.default.homeDirectoryForCurrentUser,
        otherLocations: [URL] = [URL(filePath: "/opt/homebrew/bin/agy"), URL(filePath: "/usr/local/bin/agy")]
    ) {
        destination = home.appending(path: ".local/bin/agy")
        self.otherLocations = otherLocations
    }

    package var loginCommand: String? {
        for url in [destination] + otherLocations {
            guard FileManager.default.isExecutableFile(atPath: url.path),
                  (try? url.resolvingSymlinksInPath().resourceValues(forKeys: [.isRegularFileKey]))?.isRegularFile == true
            else { continue }
            return url == destination ? "~/.local/bin/agy login" : "\(url.path) login"
        }
        return nil
    }

    package func install(verifying: @MainActor @Sendable () -> Void) async throws {
        guard loginCommand == nil else { return }
        guard !FileManager.default.fileExists(atPath: destination.path) else { throw Failure.destination }
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForResource = 300
        let session = URLSession(configuration: config, delegate: NoRedirects(), delegateQueue: nil)
        defer { session.finishTasksAndInvalidate() }
        let (data, response) = try await session.data(from: Platform.current.manifestURL)
        guard (response as? HTTPURLResponse)?.statusCode == 200 else { throw Failure.download }
        let manifest = try Manifest.decode(data, platform: .current)
        let (archive, result) = try await session.download(from: manifest.url)
        defer { try? FileManager.default.removeItem(at: archive) }
        guard (result as? HTTPURLResponse)?.statusCode == 200 else { throw Failure.download }
        await verifying()
        try manifest.verify(archive)
        guard loginCommand == nil else { return }
        do {
            try unpackAndInstall(archive)
        } catch let failure as Failure {
            throw failure
        } catch {
            throw Failure.destination
        }
    }

    package func unpackAndInstall(_ archive: URL) throws {
        let files = FileManager.default
        let bin = destination.deletingLastPathComponent()
        try files.createDirectory(at: bin, withIntermediateDirectories: true)
        let staging = bin.appending(path: ".agy-install-\(UUID().uuidString)")
        try files.createDirectory(at: staging, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        defer { try? files.removeItem(at: staging) }

        // 只把指定成员的内容写到我们创建的文件，不让归档指定路径、链接或权限。
        let binary = staging.appending(path: "agy")
        guard files.createFile(atPath: binary.path, contents: nil, attributes: [.posixPermissions: 0o700])
        else { throw Failure.destination }
        let output = try FileHandle(forWritingTo: binary)
        let tar = Process()
        tar.executableURL = URL(filePath: "/usr/bin/tar")
        tar.arguments = ["-xOzf", archive.path, "antigravity"]
        tar.environment = ["PATH": "/usr/bin:/bin"]
        tar.standardOutput = output
        tar.standardError = FileHandle.nullDevice
        try tar.run()
        tar.waitUntilExit()
        try output.close()
        guard tar.terminationStatus == 0, Self.isGoogleCLI(binary) else { throw Failure.verification }
        try Self.publish(binary, to: destination)
    }

    // 同一文件系统内原子发布。下载期间若另一个安装进程抢先完成，保留已有文件。
    package static func publish(_ binary: URL, to destination: URL) throws {
        guard renamex_np(binary.path, destination.path, UInt32(RENAME_EXCL)) == 0
        else { throw Failure.destination }
    }

    private static func isGoogleCLI(_ binary: URL) -> Bool {
        let rule = """
            identifier "cli" and anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] exists \
            and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = "EQHXZ8M8AV"
            """
        var requirement: SecRequirement?
        var code: SecStaticCode?
        let flags = SecCSFlags()
        guard SecRequirementCreateWithString(rule as CFString, flags, &requirement) == errSecSuccess,
              let requirement,
              SecStaticCodeCreateWithPath(binary as CFURL, flags, &code) == errSecSuccess, let code
        else { return false }
        return SecStaticCodeCheckValidity(code, flags, requirement) == errSecSuccess
    }
}

private final class NoRedirects: NSObject, URLSessionTaskDelegate {
    func urlSession(
        _ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest, completionHandler: @escaping @Sendable (URLRequest?) -> Void
    ) {
        completionHandler(nil)
    }
}

@MainActor
package final class AGYCLISetup: ObservableObject {
    package enum State: Equatable {
        case missing, downloading, verifying, installed(String), failed(AGYCLIInstaller.Failure)
    }

    private let installer: AGYCLIInstaller
    @Published package private(set) var state: State = .missing

    package init(installer: AGYCLIInstaller = AGYCLIInstaller()) {
        self.installer = installer
        check()
    }

    package var busy: Bool { state == .downloading || state == .verifying }

    package func check() {
        guard !busy else { return }
        if let command = installer.loginCommand {
            state = .installed(command)
        } else if case .installed = state {
            state = .missing
        }
    }

    package func install() async {
        guard !busy else { return }
        state = .downloading
        do {
            try await installer.install { self.state = .verifying }
            state = installer.loginCommand.map(State.installed) ?? .failed(.destination)
        } catch {
            state = installer.loginCommand.map(State.installed) ?? .failed(error as? AGYCLIInstaller.Failure ?? .download)
        }
    }
}
