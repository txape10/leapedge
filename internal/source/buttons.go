package source

// MouseButtonKeys are the only virtual-key codes LeapEdge reads on Windows:
// the left, right and middle buttons and the two side buttons of the mouse
// (VK_LBUTTON, VK_RBUTTON, VK_MBUTTON, VK_XBUTTON1, VK_XBUTTON2). It never reads
// a keyboard key; a test keeps this list to mouse buttons only.
var MouseButtonKeys = [...]int{0x01, 0x02, 0x04, 0x05, 0x06}
