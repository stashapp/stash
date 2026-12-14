import React, { useState } from "react";
import { FormattedMessage, useIntl } from "react-intl";
import { useHistory } from "react-router-dom";
import { baseURL } from "../core/createClient";
import { useToast } from "../hooks/Toast";
import { AlertModal } from "./Shared/Alert";
import { Icon } from "./Shared/Icon";
import { Button } from "react-bootstrap";
import { faPowerOff } from "@fortawesome/free-solid-svg-icons";

export const ShutdownButton: React.FC = () => {
  const [showShutdownDialog, setShowShutdownDialog] = useState(false);
  const intl = useIntl();
  const Toast = useToast();
  const history = useHistory();

  function shutdown() {
    fetch(`${baseURL}shutdown`)
      .then((r: Response) => {
        if (!r.ok) {
          throw new Error(
            intl.formatMessage({ id: "errors.shutdown_failure" })
          );
        }
        history.push("/goodbye");
      })
      .catch((e: Error) => Toast.error(e))
      .finally(() => setShowShutdownDialog(false));
  }

  return (
    <>
      <AlertModal
        show={showShutdownDialog}
        text={<FormattedMessage id="dialogs.shutdown_confirm" />}
        onConfirm={() => shutdown()}
        onCancel={() => setShowShutdownDialog(false)}
      />
      <Button
        onClick={() => setShowShutdownDialog(true)}
        className="minimal shutdown d-flex align-items-center"
        title={intl.formatMessage({ id: "actions.shutdown" })}
      >
        <Icon icon={faPowerOff} />
      </Button>
    </>
  );
};
