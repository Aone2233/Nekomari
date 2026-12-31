import React, { useId, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Info } from "lucide-react";
import { Popover, Dialog, Box } from "@radix-ui/themes";
import { useIsMobile } from "@/hooks/use-mobile";

interface TipsProps {
  size?: string;
  color?: string;
  children?: React.ReactNode;
  trigger?: React.ReactNode;
  mode?: "popup" | "dialog" | "auto";
  side?: "top" | "right" | "bottom" | "left";
  /** Names the icon and what it opens. A `trigger` with text keeps that text as its name. */
  ariaLabel?: string;
}

const Tips: React.FC<TipsProps & React.HTMLAttributes<HTMLDivElement>> = ({
  size = "16",
  color = "gray",
  trigger,
  children,
  side = "bottom",
  mode = "popup",
  ariaLabel,
  ...props
}) => {
  const { t } = useTranslation();
  const [isOpen, setIsOpen] = useState(false);
  const isMobile = useIsMobile();
  const contentId = useId();
  const popoverRef = useRef<HTMLDivElement>(null);
  // Set while the popover is open only because the pointer is over it. It must not take
  // focus then: the user may be typing or reading somewhere else.
  const hovering = useRef(false);

  // determine whether to render a Dialog instead of a Popover
  const isDialog = mode === "dialog" || (mode === "auto" && isMobile);

  const label = ariaLabel ?? t("common.help");
  const triggerProps = {
    type: "button" as const,
    "aria-label": trigger ? undefined : label,
    className: "flex items-center justify-center rounded-full font-bold cursor-pointer",
    children: trigger ?? <Info color={color} size={size} />,
  };
  // Focus lands on the box itself, so its description is what gets read out.
  const contentProps = { "aria-label": label, "aria-describedby": contentId };

  return (
    <div className="relative inline-block km-ui-tips" {...props}>
      {isDialog ? (
        <Dialog.Root open={isOpen} onOpenChange={setIsOpen}>
          <Dialog.Trigger>
            <button {...triggerProps} />
          </Dialog.Trigger>
          <Dialog.Content {...contentProps}>
            <div id={contentId}>{children}</div>
            {/* Without a key to press, TalkBack users need something to close it with. */}
            <Dialog.Close>
              <button type="button" className="sr-only focus-visible:not-sr-only">
                {t("common.close")}
              </button>
            </Dialog.Close>
          </Dialog.Content>
        </Dialog.Root>
      ) : (
        <Popover.Root open={isOpen} onOpenChange={setIsOpen}>
          <Popover.Trigger>
            <button
              {...triggerProps}
              onClick={(event) => {
                if (!hovering.current) return;
                // Hovering has opened it already, and a tap on a tablet hovers first:
                // toggling would close it again. The click asks for its content instead.
                event.preventDefault();
                hovering.current = false;
                popoverRef.current?.focus();
              }}
              onMouseEnter={
                !isMobile
                  ? () => {
                      if (!isOpen) hovering.current = true;
                      setIsOpen(true);
                    }
                  : undefined
              }
              onMouseLeave={!isMobile ? () => setIsOpen(false) : undefined}
            />
          </Popover.Trigger>
          <Popover.Content
            {...contentProps}
            ref={popoverRef}
            side={side}
            sideOffset={5}
            // The default of 480px is wider than a phone. A node's warning has a line per problem.
            maxWidth="min(480px, calc(100vw - 20px))"
            className="whitespace-pre-line"
            onMouseEnter={!isMobile ? () => setIsOpen(true) : undefined}
            onMouseLeave={!isMobile ? () => setIsOpen(false) : undefined}
            onOpenAutoFocus={(event) => {
              if (hovering.current) event.preventDefault();
            }}
            onCloseAutoFocus={(event) => {
              if (hovering.current) event.preventDefault();
              hovering.current = false;
            }}
            // style={{
            //   padding: "0.5rem",
            //   border: "none",
            //   boxShadow:
            //     "hsl(206 22% 7% / 35%) 0px 10px 38px -10px, hsl(206 22% 7% / 20%) 0px 10px 20px -15px",
            //   borderRadius: "var(--radius-3)",
            //   zIndex: 5,
            //   minWidth: isMobile ? "12rem" : "16rem",
            //   maxWidth: isMobile ? "80vw" : "16rem",
            //   backgroundColor: "var(--accent-3)",
            //   color: "var(--gray-12)",
            // }}
          >
            <Box id={contentId} className="relative text-sm min-w-48">
              {children}
            </Box>
          </Popover.Content>
        </Popover.Root>
      )}
    </div>
  );
};

export default Tips;
