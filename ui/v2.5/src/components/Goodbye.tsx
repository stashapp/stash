import { faExclamation } from "@fortawesome/free-solid-svg-icons";
import React from "react";
import { Alert } from "react-bootstrap";
import { FormattedMessage } from "react-intl";
import { Icon } from "./Shared/Icon";

export const Goodbye: React.FC = () => {
  return (
    <div className="SuccessMessage-container">
      <Alert variant="success" className="SuccessMessage">
        <Alert.Heading className="SuccessMessage-header">
          <Icon icon={faExclamation} />
          <FormattedMessage id="shutdown_complete_header" />
        </Alert.Heading>
        <div className="SuccessMessage-Content message">
          <FormattedMessage id="shutdown_complete_message" />
        </div>
      </Alert>
    </div>
  );
};
