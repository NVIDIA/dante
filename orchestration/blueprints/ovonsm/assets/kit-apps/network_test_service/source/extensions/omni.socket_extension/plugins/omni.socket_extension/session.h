// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

#pragma once

// clang-format off
#define CARB_EXPORTS

#include <carb/PluginUtils.h>
#include <atomic>
#include <memory>
#include <thread>
#include <vector>
#include <iostream>
#include <boost/asio.hpp>
// clang-format on

class session : public std::enable_shared_from_this<session>
{
  public:
  session(boost::asio::ip::tcp::socket socket)
      : socket_(std::move(socket)) {}

  void run()
  {
    wait_for_request();
  }

  private:
  void wait_for_request()
  {

    auto self(shared_from_this());

    // clang-format off
    boost::asio::async_read_until(socket_, buffer_, "\0", [this, self](boost::system::error_code ec, std::size_t /*length*/)
    {
        if (!ec)
        {
          std::string data{ std::istreambuf_iterator<char>(&buffer_), std::istreambuf_iterator<char>()};
          CARB_LOG_INFO("Message Received: %s", data.c_str());
          boost::asio::async_write(socket_, boost::asio::buffer(data), [this, self](boost::system::error_code ec, std::size_t /*length*/) {
            if (!ec)
            {
              CARB_LOG_INFO("Write done");
            }
            else {
              CARB_LOG_ERROR("Async Write Error: %s", ec.message().c_str());
            }
          });

        }
        else
        {
          CARB_LOG_ERROR("Async Read Error: %s", ec.message().c_str());
        }
    });
    // clang-format on
  }

  private:
  boost::asio::ip::tcp::socket socket_;
  boost::asio::streambuf buffer_;
};