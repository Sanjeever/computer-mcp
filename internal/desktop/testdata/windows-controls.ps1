& {
    $ErrorActionPreference = 'Stop'
    $title = 'Computer MCP controls fixture'
    $script:submissions = 0
    if ($env:COMPUTER_MCP_FIXTURE_FRAMEWORK -eq 'wpf') {
        Add-Type -AssemblyName PresentationFramework
        $window = New-Object System.Windows.Window
        $window.Title = $title
        $window.Left = 200
        $window.Top = 200
        $window.Width = 380
        $window.Height = 220
        $panel = New-Object System.Windows.Controls.StackPanel
        $field = New-Object System.Windows.Controls.TextBox
        $button = New-Object System.Windows.Controls.Button
        $button.Content = 'Commit...'
        [System.Windows.Automation.AutomationProperties]::SetAutomationId($field, 'fixture_input')
        [System.Windows.Automation.AutomationProperties]::SetAutomationId($button, 'fixture_command')
        $panel.Children.Add($field) | Out-Null
        $panel.Children.Add($button) | Out-Null
        $window.Content = $panel
        $window.Add_ContentRendered({
            $helper = New-Object System.Windows.Interop.WindowInteropHelper $window
            [Console]::WriteLine($helper.Handle.ToInt64())
        })
    } else {
        Add-Type -AssemblyName System.Windows.Forms
        $window = New-Object System.Windows.Forms.Form
        $window.Text = $title
        $window.StartPosition = 'Manual'
        $window.SetBounds(200, 200, 380, 220)
        $field = New-Object System.Windows.Forms.TextBox
        $field.Name = 'fixture_input'
        $field.SetBounds(10, 10, 275, 30)
        $button = New-Object System.Windows.Forms.Button
        $button.Name = 'fixture_command'
        $button.Text = 'Commit...'
        $button.SetBounds(10, 60, 120, 35)
        $window.Controls.Add($field)
        $window.Controls.Add($button)
        $window.Add_Shown({ [Console]::WriteLine($window.Handle.ToInt64()) })
    }
    $button.Add_Click({
        $script:submissions++
        if ($field.Text -eq 'fixture' -and $script:submissions -eq 1) {
            $field.Text = 'submitted'
        } else {
            $field.Text = 'rejected'
        }
    })
    $window.ShowDialog() | Out-Null
}
