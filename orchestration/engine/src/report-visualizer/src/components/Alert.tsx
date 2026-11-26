// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import "../App.css";

export type AlertType = "success" | "error" | "info" | "warning";

type AlertProps = {
  type: AlertType | null;
  message: string | null;
  setAlertMsg: (alertMsg: { type: AlertType; message: string } | null) => void;
};

function Alert(props: AlertProps) {
  if (props.message == null) {
    return null;
  }
  const color: AlertType = props.type ?? "info";
  return (
    <div className={`header-alert header-alert-${color}`} role="alert">
      <span className="header-alert-message">{props.message}</span>
      <button
        type="button"
        className="header-alert-close"
        aria-label="Dismiss notification"
        onClick={() => props.setAlertMsg(null)}
      >
        x
      </button>
    </div>
  );
}

export type alerter = (type: AlertType, message: string) => void;

export default Alert;
