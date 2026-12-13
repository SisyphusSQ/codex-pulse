import CodexPulseAppSupport
import SwiftUI

struct AGYCLISetupView: View {
    @ObservedObject var setup: AGYCLISetup
    let localization: AppLocalization
    var showLogin = true
    @State private var requestedInstall = false
    @Environment(\.scenePhase) private var scenePhase

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            switch setup.state {
            case .installed(let command):
                if showLogin || requestedInstall {
                    Label(localization.text("agy.cli.installed"), systemImage: "checkmark.circle")
                    Text(verbatim: command).font(.system(.callout, design: .monospaced)).textSelection(.enabled)
                }
            case .downloading, .verifying:
                HStack(spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text(localization.text(setup.state == .downloading ? "agy.cli.downloading" : "agy.cli.verifying"))
                }
            case .missing, .failed:
                Label(localization.text("agy.cli.missing"), systemImage: "terminal")
                    .font(.headline)
                Text(localization.text("agy.cli.hint"))
                    .font(.callout).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                if case .failed(let reason) = setup.state {
                    let key = switch reason {
                    case .download: "agy.cli.failure.download"
                    case .verification: "agy.cli.failure.verification"
                    case .destination: "agy.cli.failure.destination"
                    }
                    Label(localization.text(key), systemImage: "exclamationmark.triangle")
                        .font(.callout).foregroundStyle(.orange)
                }
                HStack {
                    Button(localization.text(setup.state == .missing ? "agy.cli.install" : "agy.cli.retry")) {
                        requestedInstall = true
                        Task { await setup.install() }
                    }
                    .accessibilityIdentifier("agy.cli.install")
                    Button(localization.text("agy.cli.check")) { setup.check() }
                        .accessibilityIdentifier("agy.cli.check")
                }
            }
        }
        .onAppear { setup.check() }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active { setup.check() }
        }
    }
}
