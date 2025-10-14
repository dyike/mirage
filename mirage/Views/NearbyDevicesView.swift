import SwiftUI

struct NearbyDevicesView: View {
    @EnvironmentObject private var coordinator: AppCoordinator
    @State private var isScanning = true

    var body: some View {
        List {
            Section("发现设备") {
                if isScanning {
                    HStack {
                        ProgressView()
                        Text("正在搜索附近的 VNC 服务器…")
                    }
                }

                if coordinator.discoveredDevices.isEmpty {
                    Text("暂未发现设备")
                        .foregroundStyle(.secondary)
                } else {
                    ForEach(coordinator.discoveredDevices) { device in
                        Button {
                            coordinator.quickConnect(to: device)
                        } label: {
                            NearbyDeviceRow(device: device)
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
        }
        .navigationTitle("附近")
        .toolbar {
            ToolbarItem(placement: .navigationBarTrailing) {
                Button(isScanning ? "停止" : "刷新") {
                    toggleScan()
                }
            }
        }
        .onAppear(perform: startScan)
        .onDisappear {
            coordinator.stopDiscovery()
            isScanning = false
        }
    }

    private func startScan() {
        isScanning = true
        coordinator.startDiscovery()
    }

    private func toggleScan() {
        if isScanning {
            isScanning = false
            coordinator.stopDiscovery()
        } else {
            isScanning = true
            coordinator.startDiscovery()
        }
    }
}

private struct NearbyDeviceRow: View {
    let device: DiscoveredDevice

    var body: some View {
        HStack(spacing: 12) {
            Image(systemName: device.iconName)
                .foregroundStyle(Color.accentColor)
            VStack(alignment: .leading, spacing: 4) {
                Text(device.name)
                    .font(.headline)
                Text("\(device.host):\(device.port)")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            Spacer()
            StatusPill(title: device.statusDescription, color: device.statusColor)
        }
        .padding(.vertical, 4)
    }
}

private struct StatusPill: View {
    let title: String
    let color: Color

    var body: some View {
        Text(title)
            .font(.caption)
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .background(color.opacity(0.15))
            .foregroundStyle(color)
            .clipShape(Capsule())
    }
}
