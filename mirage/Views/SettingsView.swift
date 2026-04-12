import SwiftUI

struct SettingsView: View {
    @EnvironmentObject private var coordinator: AppCoordinator

    var body: some View {
        List {
            Section("常规") {
                Toggle("默认开启触控板模式", isOn: $coordinator.settings.defaultTrackpadMode)
                Toggle("显示指针覆盖", isOn: $coordinator.settings.showPointerOverlay)
            }

            Section("显示") {
                Picker("默认缩放", selection: $coordinator.settings.defaultZoomLevel) {
                    ForEach(SettingsStore.ZoomLevel.allCases, id: \.self) { level in
                        Text(level.title).tag(level)
                    }
                }
                Picker("主屏策略", selection: $coordinator.settings.displayStrategy) {
                    ForEach(SettingsStore.DisplayStrategy.allCases, id: \.self) { strategy in
                        Text(strategy.title).tag(strategy)
                    }
                }
            }

            Section("编码") {
                Picker("压缩方式", selection: $coordinator.settings.encodingPreference) {
                    ForEach(SettingsStore.EncodingPreference.allCases, id: \.self) { option in
                        Text(option.title).tag(option)
                    }
                }
            }

            Section("网络") {
                Stepper(value: $coordinator.settings.defaultPort, in: 1...65535) {
                    Text("默认端口: \(coordinator.settings.defaultPort)")
                }
                Toggle("启用 TLS", isOn: $coordinator.settings.useTLS)
                Toggle("开启连续更新", isOn: $coordinator.settings.allowContinuousUpdates)
            }

            Section("诊断") {
                Button("导出日志") {
                    coordinator.exportLogs()
                }
                Button("重置所有设置", role: .destructive) {
                    coordinator.resetSettings()
                }
            }
        }
        .navigationTitle("设置")
        .listStyle(.insetGrouped)
    }
}

#if DEBUG
struct SettingsView_Previews: PreviewProvider {
    static var previews: some View {
        NavigationStack {
            SettingsView()
                .environmentObject(AppCoordinator())
        }
    }
}
#endif
