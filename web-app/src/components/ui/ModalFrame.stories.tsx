// +feature: ui-modal
import type { Meta, StoryObj } from "@storybook/react";
import { ModalFrame, ModalHeading } from "./ModalFrame";
import { Button } from "./Button";

const meta: Meta = { title: "UI/ModalFrame" };
export default meta;
type Story = StoryObj;

const body = (
  <div style={{ padding: 24 }}>
    <ModalHeading>Frame</ModalHeading>
    <p>Backdrop, focus trap, Escape and scroll lock come from the frame.</p>
    <Button>Action</Button>
  </div>
);

export const Dialog: Story = { render: () => <ModalFrame onClose={() => {}}>{body}</ModalFrame> };
export const BottomSheet: Story = { render: () => <ModalFrame variant="sheet" onClose={() => {}}>{body}</ModalFrame> };
export const Drawer: Story = { render: () => <ModalFrame variant="drawer" onClose={() => {}}>{body}</ModalFrame> };
