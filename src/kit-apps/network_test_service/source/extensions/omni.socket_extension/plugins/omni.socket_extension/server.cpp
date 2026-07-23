// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//  clang-format off
#include "server.h"
#include "session.h"
#include <iostream>
// clang-format on

/*********************************************************
 *
 *
 * InitializeServer
 *
 * *********************************************************/

void Server::InitializeServer(std::vector<int> tcp_ports,
                              std::vector<int> udp_ports)
{
  running_ = true;
  for (const auto &port : tcp_ports)
  {
    auto acceptor = std::make_shared<boost::asio::ip::tcp::acceptor>(
        io_context_, boost::asio::ip::tcp::endpoint(boost::asio::ip::tcp::v4(), port));
    tcp_acceptors_.push_back(acceptor);
    CreateTcpConnectionListener(std::ref(*acceptor));
  }

  for (const auto &port : udp_ports)
  {
    auto socket = std::make_shared<boost::asio::ip::udp::socket>(
        io_context_, boost::asio::ip::udp::endpoint(boost::asio::ip::udp::v4(), port));
    udp_sockets_.push_back(socket);
    CreateUdpConnectionListener(std::ref(*socket));
  }

  for (size_t i = 0; i < kNumThreadsInPool; ++i)
  {
    thread_pool_.emplace_back([this]()
                              {
      while (running_)
      {
        io_context_.run();
      } });
  }
}

/*********************************************************
 *
 *
 * TerminateServer
 *
 * *********************************************************/
void Server::TerminateServer()
{
  running_ = false;
  for (auto &socket : udp_sockets_)
  {
    socket->shutdown(boost::asio::ip::udp::socket::shutdown_both);
    socket->close();
  }
  for (auto &acceptor : tcp_acceptors_)
  {
    acceptor->close();
  }
  io_context_.stop();
  for (auto &t : thread_pool_)
  {
    if (t.joinable())
    {
      t.join();
    }
  }
}

/*********************************************************
 *
 *
 * CreateUdpConnectionListener
 *
 * *********************************************************/
void Server::CreateUdpConnectionListener(boost::asio::ip::udp::socket &socket)
{
  if (running_)
  {
    CARB_LOG_INFO("Listening for UDP connection on: %d", socket.local_endpoint().port());

    auto buffer = std::make_shared<std::array<char, 1024>>();
    auto sender_endpoint = std::make_shared<boost::asio::ip::udp::endpoint>();

    socket.async_receive_from(
        boost::asio::buffer(*buffer), *sender_endpoint,
        [=, &socket](boost::system::error_code ec, std::size_t bytes_received) mutable
        {
          HandleUdpMessage(socket, ec, bytes_received, buffer, sender_endpoint);
          // Continue listening for the next datagram
          CreateUdpConnectionListener(socket);
        });
  }
}

/*********************************************************
 *
 *
 * HandleUdpMessage
 *
 * *********************************************************/
void Server::HandleUdpMessage(boost::asio::ip::udp::socket &socket,
                              boost::system::error_code ec,
                              std::size_t bytes_received,
                              std::shared_ptr<std::array<char, 1024>> buffer,
                              std::shared_ptr<boost::asio::ip::udp::endpoint> sender_endpoint)
{
  if (!ec)
  {
    CARB_LOG_INFO("Received data from: %s : %d", sender_endpoint->address().to_string().c_str(), sender_endpoint->port());

    std::string data(buffer->data(), bytes_received);
    CARB_LOG_INFO("Data: %s", data.c_str());

    // Send the message back to the sender
    socket.async_send_to(
        boost::asio::buffer(data), *sender_endpoint,
        [=](boost::system::error_code send_ec, std::size_t bytes_sent)
        {
          if (!send_ec)
          {
            CARB_LOG_INFO("Sent response to: %s : %d", sender_endpoint->address().to_string().c_str(), sender_endpoint->port());
          }
          else
          {
            CARB_LOG_ERROR("Error sending response: %s", send_ec.message().c_str());
          }
        });
  }
  else
  {
    CARB_LOG_ERROR("Error on receive: %s", ec.message().c_str());
  }
}

/*********************************************************
 *
 *
 * CreateTcpConnectionListener
 *
 * *********************************************************/
void Server::CreateTcpConnectionListener(boost::asio::ip::tcp::acceptor &acceptor)
{
  CARB_LOG_INFO("Listening for TCP connection on: %d", acceptor.local_endpoint().port());
  acceptor.async_accept(
      [&](boost::system::error_code ec, boost::asio::ip::tcp::socket socket)
      {
        HandleTcpMessage(acceptor, ec, std::move(socket));
      });
}

/*********************************************************
 *
 *
 * HandleAccept
 *
 * *********************************************************/
void Server::HandleTcpMessage(boost::asio::ip::tcp::acceptor &acceptor,
                              boost::system::error_code ec,
                              boost::asio::ip::tcp::socket socket)
{
  if (running_)
  {
    if (!ec)
    {
      CARB_LOG_INFO("Creating session on: %s:%d", socket.remote_endpoint().address().to_string().c_str(), socket.remote_endpoint().port());

      std::make_shared<session>(std::move(socket))->run();
    }
    else
    {
      CARB_LOG_ERROR("Error on async accept: %s", ec.message().c_str());
    }
    CreateTcpConnectionListener(acceptor);
  }
}