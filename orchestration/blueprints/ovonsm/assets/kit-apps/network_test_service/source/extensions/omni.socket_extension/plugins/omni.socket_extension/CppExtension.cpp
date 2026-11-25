// SPDX-FileCopyrightText: Copyright (c) 2024 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

#define CARB_EXPORTS

#include <carb/PluginUtils.h>
#include <carb/events/EventsUtils.h>
#include <carb/logging/Log.h>

#include <omni/ext/IExt.h>
#include <omni/kit/IApp.h>

#include "server.h"
#include <memory>

#define EXTENSION_NAME "omni.socket_extension.plugin"

using namespace carb;

// Plugin Implementation Descriptor
const struct carb::PluginImplDesc kPluginImpl = {
    EXTENSION_NAME,                          // Name of the plugin (e.g. "carb.dictionary.plugin"). Must be globally unique.
    "Example of a native plugin extension.", // Helpful text describing the plugin.  Used for debugging/tools.
    "NVIDIA",                                // Author
    carb::PluginHotReload::eEnabled,         // If hot reloading is supported by the plugin.  (Note: hot reloading is deprecated)
    "dev"                                    // Build version of the plugin.
};

// List dependencies for this plugin
CARB_PLUGIN_IMPL_DEPS(omni::kit::IApp, carb::logging::ILogging)

class NativeExtensionExample : public omni::ext::IExt
{
  public:
  void onStartup(const char *extId) override
  {
    printf(EXTENSION_NAME ": in onStartup\n");
    server_ = std::make_unique<Server>();
    std::vector<int> tcp_ports = {8800, 49100};
    std::vector<int> udp_ports = {1024};
    server_->InitializeServer(tcp_ports, udp_ports);
  }

  void onShutdown() override
  {
    printf(EXTENSION_NAME ": in onShutdown\n");
    server_->TerminateServer();
  }

  private:
  std::unique_ptr<Server> server_;
};

// Generate boilerplate code
CARB_PLUGIN_IMPL(kPluginImpl, NativeExtensionExample)

// There must be a fillInterface(InterfaceType&) function for each interface type that is exported by this plugin.
void fillInterface(NativeExtensionExample &iface)
{
}
