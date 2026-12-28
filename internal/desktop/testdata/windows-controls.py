# /// script
# requires-python = ">=3.11"
# dependencies = ["PySide6-Essentials==6.9.3"]
# ///
"""Private-desktop Qt fixture. The MCP server never runs this module."""

from PySide6.QtWidgets import QApplication, QLineEdit, QPushButton, QVBoxLayout, QWidget

app = QApplication([])
window = QWidget()
window.setWindowTitle("Computer MCP controls fixture")
layout = QVBoxLayout(window)
field = QLineEdit()
field.setObjectName("fixture_input")
field.setAccessibleIdentifier("fixture_input")
field.setAccessibleName("Fixture input")
button = QPushButton("Commit...")
button.setAccessibleIdentifier("fixture_command")
layout.addWidget(field)
layout.addWidget(button)
submissions = 0


def submit():
    global submissions
    submissions += 1
    valid = field.text() == "fixture" and submissions == 1
    field.setText("submitted" if valid else "rejected")


button.clicked.connect(submit)
window.show()
app.exec()
