import { faCalendar } from "@fortawesome/free-regular-svg-icons";
import React, { forwardRef, useMemo } from "react";
import { Button, InputGroup, Form } from "react-bootstrap";
import ReactDatePicker from "react-datepicker";
import TextUtils from "src/utils/text";
import { normalizeDateString } from "src/utils/yup";
import { Icon } from "./Icon";

import "react-datepicker/dist/react-datepicker.css";
import { useIntl } from "react-intl";
import { PatchComponent } from "src/patch";
import { faBan, faTimes } from "@fortawesome/free-solid-svg-icons";
import { LockFieldButton, useFieldLocked } from "./LockFieldButton";

interface IProps {
  groupClassName?: string;
  className?: string;
  disabled?: boolean;
  value: string;
  isTime?: boolean;
  onValueChange(value: string): void;
  placeholder?: string;
  placeholderOverride?: string;
  error?: string;
  appendBefore?: React.ReactNode;
  appendAfter?: React.ReactNode;
}

const ShowPickerButton = forwardRef<
  HTMLButtonElement,
  {
    onClick: (event: React.MouseEvent) => void;
  }
>(({ onClick }, ref) => (
  <Button variant="secondary" onClick={onClick} ref={ref}>
    <Icon icon={faCalendar} />
  </Button>
));

const _DateInput: React.FC<IProps> = (origProps: IProps) => {
  const intl = useIntl();
  const locked = useFieldLocked();
  const props = locked ? { ...origProps, disabled: true } : origProps;

  const {
    groupClassName = "date-input-group",
    className = "date-input text-input",
  } = props;

  const date = useMemo(() => {
    const toDate = props.isTime
      ? TextUtils.stringToFuzzyDateTime
      : TextUtils.stringToFuzzyDate;
    if (props.value) {
      const ret = toDate(props.value);
      if (ret && !Number.isNaN(ret.getTime())) {
        return ret;
      }
    }
  }, [props.value, props.isTime]);

  function maybeRenderButton() {
    if (!props.disabled) {
      const dateToString = props.isTime
        ? TextUtils.dateTimeToString
        : TextUtils.dateToString;

      return (
        <ReactDatePicker
          selected={date}
          onChange={(v) => {
            props.onValueChange(v ? dateToString(v) : "");
          }}
          customInput={<ShowPickerButton onClick={() => {}} />}
          showMonthDropdown
          showYearDropdown
          scrollableMonthYearDropdown
          scrollableYearDropdown
          maxDate={new Date()}
          yearDropdownItemNumber={100}
          portalId="date-picker-portal"
          showTimeSelect={props.isTime}
        />
      );
    }
  }

  const formatHint = intl.formatMessage({
    id: props.isTime ? "datetime_format" : "date_format",
  });

  const placeholderText = props.placeholder
    ? `${props.placeholder} (${formatHint})`
    : formatHint;

  function normalizeOnBlur() {
    if (!props.value) return;

    const separator = props.isTime ? " " : undefined;
    const datePart = separator
      ? props.value.split(separator, 1)[0]
      : props.value;
    const normalizedDate = normalizeDateString(datePart);
    if (!normalizedDate) return;

    const suffix = separator ? props.value.slice(datePart.length) : "";
    const normalized = `${normalizedDate}${suffix}`;
    if (normalized !== props.value) {
      props.onValueChange(normalized);
    }
  }

  return (
    <InputGroup hasValidation className={groupClassName}>
      <Form.Control
        className={className}
        disabled={props.disabled}
        value={props.value}
        onChange={(e) => props.onValueChange(e.currentTarget.value)}
        onBlur={normalizeOnBlur}
        placeholder={
          !props.disabled
            ? (props.placeholderOverride ?? placeholderText)
            : undefined
        }
        isInvalid={!!props.error}
      />
      <LockFieldButton />
      <InputGroup.Append>
        {props.appendBefore}
        {maybeRenderButton()}
        {props.appendAfter}
      </InputGroup.Append>
      <Form.Control.Feedback type="invalid">
        {props.error}
      </Form.Control.Feedback>
    </InputGroup>
  );
};

export const DateInput = PatchComponent("DateInput", _DateInput);

interface IBulkUpdateDateInputProps
  extends Omit<IProps, "onValueChange" | "value"> {
  value: string | null | undefined;
  valueChanged: (value: string | null | undefined) => void;
  unsetDisabled?: boolean;
  as?: React.ElementType;
  error?: string;
}

export const BulkUpdateDateInput: React.FC<IBulkUpdateDateInputProps> = ({
  valueChanged,
  unsetDisabled,
  ...props
}) => {
  const intl = useIntl();

  const unset = props.value === undefined;

  const unsetButton = !unsetDisabled ? (
    <Button
      variant="secondary"
      onClick={() => valueChanged(undefined)}
      title={intl.formatMessage({ id: "actions.unset" })}
      disabled={unset}
    >
      <Icon icon={faBan} />
    </Button>
  ) : undefined;

  const clearButton =
    props.value !== null ? (
      <Button
        className="minimal"
        variant="secondary"
        onClick={() => valueChanged(null)}
        title={intl.formatMessage({ id: "actions.clear" })}
      >
        <Icon icon={faTimes} />
      </Button>
    ) : undefined;

  const placeholderValue =
    props.value === null
      ? `<${intl.formatMessage({ id: "empty_value" })}>`
      : props.value === undefined
        ? `<${intl.formatMessage({ id: "existing_value" })}>`
        : undefined;

  function outValue(v: string | undefined) {
    if (v === "") {
      return null;
    }

    return v;
  }

  return (
    <DateInput
      {...props}
      value={props.value ?? ""}
      placeholderOverride={placeholderValue}
      onValueChange={(v) => valueChanged(outValue(v))}
      groupClassName="bulk-update-date-input"
      className="date-input text-input"
      appendBefore={clearButton}
      appendAfter={unsetButton}
    />
  );
};
