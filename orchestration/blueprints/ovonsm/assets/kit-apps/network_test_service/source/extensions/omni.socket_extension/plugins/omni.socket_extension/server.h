// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

#pragma once

// clang-format off
#include <atomic>
#include <memory>
#include <thread>
#include <vector>
#include <boost/asio.hpp>
// clang-format on

class Server
{
  public:
  void InitializeServer(std::vector<int> tcp_ports, std::vector<int> udp_ports);
  void TerminateServer();

  private:
  std::atomic<bool> running_{false};
  boost::asio::io_context io_context_;
  std::vector<std::thread> thread_pool_;
  std::vector<std::shared_ptr<boost::asio::ip::tcp::acceptor>> tcp_acceptors_;
  std::vector<std::shared_ptr<boost::asio::ip::udp::socket>> udp_sockets_;
  static const int kNumThreadsInPool = 2;

  void CreateTcpConnectionListener(boost::asio::ip::tcp::acceptor &acceptor);
  void CreateUdpConnectionListener(boost::asio::ip::udp::socket &socket);
  void HandleUdpMessage(boost::asio::ip::udp::socket &socket,
                        boost::system::error_code ec,
                        std::size_t bytes_received,
                        std::shared_ptr<std::array<char, 1024>> buffer,
                        std::shared_ptr<boost::asio::ip::udp::endpoint> sender_endpoint);
  void HandleTcpMessage(boost::asio::ip::tcp::acceptor &acceptor,
                        boost::system::error_code ec,
                        boost::asio::ip::tcp::socket socket);
};