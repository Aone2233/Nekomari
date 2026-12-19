import { Flex, Text } from "@radix-ui/themes";
import { publicAsset } from "@/lib/publicAsset";

import ColorSwitch from "./ColorSwitch";
import LanguageSwitch from "./Language";
import ThemeSwitch from "./ThemeSwitch";

export default function GuideHeader() {
  return (
    <Flex justify="between" align="center" gap="4" className="km-guide-header w-full">
      <Flex align="center" gap="2">
        <img
          src={publicAsset("pwa-icon.webp")}
          alt="Nekomari"
          className="size-9 object-contain"
        />
        <Text size="3" weight="bold">
          Nekomari
        </Text>
      </Flex>
      <Flex gap="2">
        <LanguageSwitch />
        <ThemeSwitch />
        <ColorSwitch />
      </Flex>
    </Flex>
  );
}
