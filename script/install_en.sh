#!/bin/sh

BEACON_BASE_PATH="/opt/beacon"
BEACON_DASHBOARD_PATH="${BEACON_BASE_PATH}/dashboard"
BEACON_AGENT_PATH="${BEACON_BASE_PATH}/agent"
BEACON_DASHBOARD_SERVICE="/etc/systemd/system/beacon-dashboard.service"
BEACON_DASHBOARD_SERVICERC="/etc/init.d/beacon-dashboard"

red='\033[0;31m'
green='\033[0;32m'
yellow='\033[0;33m'
plain='\033[0m'
export PATH="$PATH:/usr/local/bin"

BEACON_MAIN_DEFAULT_VERSION="v0.20.27"
BEACON_AGENT_DEFAULT_VERSION="v0.20.27"

os_arch=""
[ -e /etc/os-release ] && grep -i "PRETTY_NAME" /etc/os-release | grep -qi "alpine" && os_alpine='1'

sudo() {
    myEUID=$(id -ru)
    if [ "$myEUID" -ne 0 ]; then
        if command -v sudo > /dev/null 2>&1; then
            command sudo "$@"
        else
            err "ERROR: sudo is not installed on the system, the action cannot be proceeded."
            exit 1
        fi
    else
        "$@"
    fi
}

check_systemd() {
    if [ "$os_alpine" != 1 ] && ! command -v systemctl >/dev/null 2>&1; then
        echo "System not supported: systemctl not found"
        exit 1
    fi
}

err() {
    printf "${red}%s${plain}\n" "$*" >&2
}

success() {
    printf "${green}%s${plain}\n" "$*"
}

info() {
    printf "${yellow}%s${plain}\n" "$*"
}

geo_check() {
    api_list="https://blog.cloudflare.com/cdn-cgi/trace https://dash.cloudflare.com/cdn-cgi/trace https://developers.cloudflare.com/cdn-cgi/trace"
    ua="Mozilla/5.0 (X11; Linux x86_64; rv:60.0) Gecko/20100101 Firefox/81.0"
    set -- "$api_list"
    for url in $api_list; do
        text="$(curl -A "$ua" -m 10 -s "$url")"
        endpoint="$(echo "$text" | sed -n 's/.*h=\([^ ]*\).*/\1/p')"
        if echo "$text" | grep -qw 'CN'; then
            isCN=true
            break
        elif echo "$url" | grep -q "$endpoint"; then
            break
        fi
    done
}

pre_check() {
    umask 077

    ## os_arch
    if uname -m | grep -q 'x86_64'; then
        os_arch="amd64"
    elif uname -m | grep -q 'i386\|i686'; then
        os_arch="386"
    elif uname -m | grep -q 'aarch64\|armv8b\|armv8l'; then
        os_arch="arm64"
    elif uname -m | grep -q 'arm'; then
        os_arch="arm"
    elif uname -m | grep -q 's390x'; then
        os_arch="s390x"
    elif uname -m | grep -q 'riscv64'; then
        os_arch="riscv64"
    fi

    ## China_IP
    if [ -z "$CN" ]; then
        geo_check
        if [ -n "$isCN" ]; then
            echo "According to the information provided by various geoip api, the current IP may be in China"
            printf "Will the installation be done with a Chinese Mirror? [Y/n] (Custom Mirror Input 3): "
            read -r input
            if [ -z "$input" ]; then
                input=Y
            fi
            case $input in
            [yY][eE][sS] | [yY])
                echo "Use Chinese Mirror"
                CN=true
                ;;

            [nN][oO] | [nN])
                echo "Do Not Use Chinese Mirror"
                ;;

            [3])
                echo "Use Custom Mirror"
                printf "Please enter a custom image (e.g. :dn-dao-github-mirror.daocloud.io). If left blank, it won't be used: "
                read -r input
                case $input in
                *)
                    CUSTOM_MIRROR=$input
                    ;;
                esac
                ;;
            *)
                echo "Do Not Use Chinese Mirror"
                ;;
            esac
        fi
    fi

    BEACON_MAIN_VERSION=$(curl -m 10 -sL "https://api.github.com/repos/railzen/beacon/releases/latest" | grep "tag_name" | head -n 1 | awk -F ":" '{print $2}' | sed 's/\"//g;s/,//g;s/ //g')
    if [ -z "$BEACON_MAIN_VERSION" ]; then
        BEACON_MAIN_VERSION=$BEACON_MAIN_DEFAULT_VERSION
        err "Get Agent version failed，use default ${BEACON_MAIN_VERSION}"
    else
        echo "Current Version： ${BEACON_MAIN_VERSION}"
    fi

    local _version=${BEACON_MAIN_VERSION}
    BEACON_AGENT_DEFAULT_VERSION=${BEACON_MAIN_VERSION}

    GITHUB_RAW_URL="raw.githubusercontent.com/railzen/beacon/main/script"
    GITHUB_URL="github.com"
    Get_Docker_URL="get.docker.com"
    Get_Docker_Argu=" "
    Docker_IMG="railzen/beacon-dashboard:${_version}"

    if [ -n "$CUSTOM_MIRROR" ]; then
        GITHUB_RAW_URL="raw.githubusercontent.com/railzen/beacon/main/script"
        GITHUB_URL=$CUSTOM_MIRROR
        Get_Docker_URL="get.docker.com"
        Get_Docker_Argu=" "
        Docker_IMG="railzen\/beacon-dashboard:${_version}"
    else
        if [ -z "$CN" ]; then
            GITHUB_RAW_URL="raw.githubusercontent.com/railzen/beacon/main/script"
            GITHUB_URL="github.com"
            Get_Docker_URL="get.docker.com"
            Get_Docker_Argu=" "
            Docker_IMG="railzen\/beacon-dashboard:${_version}"
        else
            GITHUB_RAW_URL="git-api.oauz.com/https://raw.githubusercontent.com/railzen/beacon/main/script"
            GITHUB_URL="git-api.oauz.com/https://github.com"
            Get_Docker_URL="git-api.oauz.com"
            Get_Docker_Argu=" "
            Docker_IMG="git-api.oauz.com\/railzen\/beacon-dashboard:${_version}"
        fi
    fi
}

installation_check() {
    if docker compose version >/dev/null 2>&1; then
        DOCKER_COMPOSE_COMMAND="docker compose"
        if sudo test -f "$BEACON_DASHBOARD_PATH/docker-compose.yaml" && [ -n "$(sudo $DOCKER_COMPOSE_COMMAND -f "$BEACON_DASHBOARD_PATH/docker-compose.yaml" ps -aq 2>/dev/null)" ]; then
            BEACON_IMAGES=$(sudo docker images --format "{{.Repository}}:{{.Tag}}" | grep -w "beacon-dashboard")
            if [ -n "$BEACON_IMAGES" ]; then
                echo "Docker image with beacon-dashboard repository exists:"
                echo "$BEACON_IMAGES"
                IS_DOCKER_BEACON=1
                FRESH_INSTALL=0
                return
            else
                echo "No Docker images with the beacon-dashboard repository were found."
            fi
        fi
    elif command -v docker-compose >/dev/null 2>&1; then
        DOCKER_COMPOSE_COMMAND="docker-compose"
        if sudo $DOCKER_COMPOSE_COMMAND -f "$BEACON_DASHBOARD_PATH/docker-compose.yaml" config >/dev/null 2>&1; then
            BEACON_IMAGES=$(sudo docker images --format "{{.Repository}}:{{.Tag}}" | grep -w "beacon-dashboard")
            if [ -n "$BEACON_IMAGES" ]; then
                echo "Docker image with beacon-dashboard repository exists:"
                echo "$BEACON_IMAGES"
                IS_DOCKER_BEACON=1
                FRESH_INSTALL=0
                return
            else
                echo "No Docker images with the beacon-dashboard repository were found."
            fi
        fi
    fi

    if [ -f "$BEACON_DASHBOARD_PATH/app" ]; then
        IS_DOCKER_BEACON=0
        FRESH_INSTALL=0
    fi

    if sudo test -f "$BEACON_DASHBOARD_PATH/app"; then
        IS_DOCKER_BEACON=0
        FRESH_INSTALL=0
    fi
}

select_version() {
    if [ -z "$IS_DOCKER_BEACON" ]; then
        info "Select your installation method(Input anything is ok if you are installing agent):"
        info "1. Docker"
        info "2. Standalone"
        while true; do
            printf "Please enter [1-2]: "
            read -r option
            case "${option}" in
                1)
                    IS_DOCKER_BEACON=1
                    break
                    ;;
                2)
                    IS_DOCKER_BEACON=0
                    break
                    ;;
                *)
                    err "Please enter the correct number [1-2]"
                    ;;
            esac
        done
    fi
}

update_script() {
    echo "> Update Script"

    curl -sL https://${GITHUB_RAW_URL}/install_en.sh -o /tmp/beacon.sh
    mv -f /tmp/beacon.sh ./beacon.sh && chmod a+x ./beacon.sh

    echo "Execute new script after 3s"
    sleep 3s
    clear
    exec ./beacon.sh
    exit 0
}

before_show_menu() {
    echo && info "* Press Enter to return to the main menu *" && read temp
    show_menu
}

install_base() {
    (command -v curl >/dev/null 2>&1 && command -v wget >/dev/null 2>&1 && command -v unzip >/dev/null 2>&1) ||
        (install_soft curl wget unzip)
}

install_arch() {
    info "Archlinux needs to add beacon-agent user to install libselinux. It will be deleted automatically after installation. It is recommended to check manually"
    read -r -p "Do you need to install libselinux? [Y/n] " input
    case $input in
    [yY][eE][sS] | [yY])
        useradd -m beacon-agent
        sed -i "$ a\beacon-agent ALL=(ALL ) NOPASSWD:ALL" /etc/sudoers
        sudo -iu beacon-agent bash -c 'gpg --keyserver keys.gnupg.net --recv-keys 4695881C254508D1;
                                        cd /tmp; git clone https://aur.archlinux.org/libsepol.git; cd libsepol; makepkg -si --noconfirm --asdeps; cd ..;
                                        git clone https://aur.archlinux.org/libselinux.git; cd libselinux; makepkg -si --noconfirm; cd ..;
                                        rm -rf libsepol libselinux'
        sed -i '/beacon-agent/d' /etc/sudoers && sleep 30s && killall -u beacon-agent && userdel -r beacon-agent
        info "Info: user beacon-agent has been deleted, Be sure to check it manually!"
        ;;
    [nN][oO] | [nN])
        echo "Libselinux will not be installed"
        ;;
    *)
        echo "Libselinux will not be installed"
        exit 0
        ;;
    esac
}

install_soft() {
    (command -v yum >/dev/null 2>&1 && sudo yum makecache && sudo yum install "$@" selinux-policy -y) ||
        (command -v apt >/dev/null 2>&1 && sudo apt update && sudo apt install "$@" selinux-utils -y) ||
        (command -v pacman >/dev/null 2>&1 && sudo pacman -Syu "$@" base-devel --noconfirm && install_arch) ||
        (command -v apt-get >/dev/null 2>&1 && sudo apt-get update && sudo apt-get install "$@" selinux-utils -y) ||
        (command -v apk >/dev/null 2>&1 && sudo apk update && sudo apk add "$@" -f)
}

install_dashboard() {
    check_systemd
    install_base

    echo "> Install Dashboard"

    # beacon Folder
    if [ ! "$FRESH_INSTALL" = 0 ]; then
        sudo mkdir -p $BEACON_DASHBOARD_PATH
    else
        echo "You may have already installed the dashboard, repeated installation will overwrite the data, please pay attention to backup."
        printf "Exit the installation? [Y/n] "
        read -r input
        case $input in
        [yY][eE][sS] | [yY])
            echo "Exit the installation."
            exit 0
            ;;
        [nN][oO] | [nN])
            echo "Continue."
            ;;
        *)
            echo "Exit the installation."
            exit 0
            ;;
        esac
    fi

    if [ -z "$IS_DOCKER_BEACON" ]; then
        select_version
    fi

    if [ "$IS_DOCKER_BEACON" = 1 ]; then
        install_dashboard_docker
    elif [ "$IS_DOCKER_BEACON" = 0 ]; then
        install_dashboard_standalone
    fi

    modify_dashboard_config 0

    if [ $# = 0 ]; then
        before_show_menu
    fi
}

install_dashboard_docker() {
    if [ ! "$FRESH_INSTALL" = 0 ]; then
        if ! command -v docker >/dev/null 2>&1; then
            echo "Installing Docker"
            if [ "$os_alpine" != 1 ]; then
                if ! curl -sL https://${Get_Docker_URL} | sudo bash -s "${Get_Docker_Argu}"; then
                    err "Script failed to get, please check if the network can link ${Get_Docker_URL}"
                    return 0
                fi
                sudo systemctl enable docker.service
                sudo systemctl start docker.service
            else
                sudo apk add docker docker-compose
                sudo rc-update add docker
                sudo rc-service docker start
            fi
            success "Docker installed successfully"
            installation_check
        fi
    fi
}

install_dashboard_standalone() {
    if [ ! -d "${BEACON_DASHBOARD_PATH}/resource/template/theme-custom" ] || [ ! -d "${BEACON_DASHBOARD_PATH}/resource/static/custom" ]; then
        sudo mkdir -p "${BEACON_DASHBOARD_PATH}/resource/template/theme-custom" "${BEACON_DASHBOARD_PATH}/resource/static/custom" >/dev/null 2>&1
    fi
}

selinux() {
    #Check SELinux
    if command -v getenforce >/dev/null 2>&1; then
        if getenforce | grep '[Ee]nfor'; then
            echo "SELinux running, closing now!"
            sudo setenforce 0 >/dev/null 2>&1
            find_key="SELINUX="
            sudo sed -ri "/^$find_key/c${find_key}disabled" /etc/selinux/config
        fi
    fi
}

pre_install_agent_bin() {

    if [ -d "${BEACON_AGENT_PATH}" ]; then
        echo "> Exist old Agent，reinstall..."
        sudo ${BEACON_AGENT_PATH}/beacon-agent service uninstall
        sudo rm -rf $BEACON_AGENT_PATH
        clean_all
    fi

    cd ~
    install_base
    selinux

    echo "> Install Agent"

    # echo "Obtaining Agent version number"


    # _version=$(curl -m 10 -sL "https://api.github.com/repos/railzen/beacon/releases/latest" | grep "tag_name" | head -n 1 | awk -F ":" '{print $2}' | sed 's/\"//g;s/,//g;s/ //g')

    # if [ -z "$_version" ]; then
    #     err "Fail to obtain Agent version, please check if the network can link https://api.github.com/repos/railzen/beacon/releases/latest"
    #     return 1
    # else
    #     echo "The current latest version is: ${_version}"
    # fi

    _version=${BEACON_AGENT_DEFAULT_VERSION}

    # beacon Folder
    sudo mkdir -p $BEACON_AGENT_PATH

    echo "Downloading Agent"
    if [ -z "$CN" ]; then
        BEACON_AGENT_URL="https://${GITHUB_URL}/railzen/beacon/releases/download/${_version}/beacon-agent_linux_${os_arch}.zip"
    else
        BEACON_AGENT_URL="https://${GITHUB_URL}/railzen/beacon/releases/download/${_version}/beacon-agent_linux_${os_arch}.zip"
    fi

    _cmd="wget -t 2 -T 60 -O beacon-agent_linux_${os_arch}.zip $BEACON_AGENT_URL >/dev/null 2>&1"
    if ! eval "$_cmd"; then
        err "Fail to download agent, please check if the network can link ${GITHUB_URL}"
        return 1
    fi

    sudo unzip -qo beacon-agent_linux_${os_arch}.zip &&
        sudo mv beacon-agent $BEACON_AGENT_PATH &&
        sudo rm -rf beacon-agent_linux_${os_arch}.zip
}

install_agent() {
    pre_install_agent_bin

    if [ $# -ge 3 ]; then
        modify_agent_config "$@"
    else
        modify_agent_config 0
    fi

    if [ $# = 0 ]; then
        before_show_menu
    fi
}

discover_agent() {
    pre_install_agent_bin

    echo "> Modify Agent Configuration"
    beacon_grpc_host=$1
    beacon_grpc_port=$2
    beacon_discover_secret=$3
    shift 3
    if [ $# -gt 0 ]; then
        args="$*"
    fi

    _cmd="sudo ${BEACON_AGENT_PATH}/beacon-agent service install -s $beacon_grpc_host:$beacon_grpc_port --auto-discover $beacon_discover_secret $args >/dev/null 2>&1"

    if ! eval "$_cmd"; then
        sudo "${BEACON_AGENT_PATH}"/beacon-agent service uninstall >/dev/null 2>&1

        if ! eval "$_cmd"; then
            err "Agent discovery failed: service could not be reinstalled"
            return 1
        fi
    fi

    if [ $? -eq 0 ]; then
        success "Agent configuration modified successfully, please wait for Agent self-restart to take effect"
    else
        err "Agent discover failed，please retry..."
    fi

    exit 0
}

modify_agent_config() {
    echo "> Modify Agent Configuration"

    if [ $# -lt 3 ]; then
        echo "Please add Agent in the Dashboard first, record the secret"
            printf "Please enter a domain that resolves to the IP where Dashboard is located (no CDN): "
            read -r beacon_grpc_host
            printf "Please enter Dashboard RPC port (default 5555): "
            read -r beacon_grpc_port
            printf "Please enter the Agent secret: "
            read -r beacon_client_secret
            printf "Do you want to enable SSL/TLS encryption for the gRPC port (--tls)? Press [y] if yes, the default is not required, and users can press Enter to skip if you don't understand: "
            read -r beacon_grpc_proxy
        echo "${beacon_grpc_proxy}" | grep -qiw 'Y' && args='--tls'
        if [ -z "$beacon_grpc_host" ] || [ -z "$beacon_client_secret" ]; then
            err "All options cannot be empty"
            before_show_menu
            return 1
        fi
        if [ -z "$beacon_grpc_port" ]; then
            beacon_grpc_port=5555
        fi
    else
        beacon_grpc_host=$1
        beacon_grpc_port=$2
        beacon_client_secret=$3
        shift 3
        if [ $# -gt 0 ]; then
            args="$*"
        fi
    fi

    _cmd="sudo ${BEACON_AGENT_PATH}/beacon-agent service install -s $beacon_grpc_host:$beacon_grpc_port -p $beacon_client_secret $args >/dev/null 2>&1"

    if ! eval "$_cmd"; then
        sudo "${BEACON_AGENT_PATH}"/beacon-agent service uninstall >/dev/null 2>&1

        if ! eval "$_cmd"; then
            err "Failed to modify Agent configuration: service could not be reinstalled"
            return 1
        fi
    fi

    success "Agent configuration modified successfully, please wait for Agent self-restart to take effect"

    #if [[ $# == 0 ]]; then
    #    before_show_menu
    #fi
}

modify_dashboard_config() {
    echo "> Modify Dashboard Configuration"

    if [ -z "$IS_DOCKER_BEACON" ]; then
        select_version
    fi


    if [ "$IS_DOCKER_BEACON" = 1 ]; then
        if [ -n "$DOCKER_COMPOSE_COMMAND" ]; then
            echo "Download Docker Script"
            _cmd="wget -t 2 -T 60 -O /tmp/beacon-docker-compose.yaml https://${GITHUB_RAW_URL}/extras/docker-compose.yaml >/dev/null 2>&1"
            if ! eval "$_cmd"; then
                err "Script failed to get, please check if the network can link ${GITHUB_RAW_URL}"
                return 0
            fi
        else
            err "Please install docker-compose manually. https://docs.docker.com/compose/install/linux/"
            before_show_menu
        fi
    fi

    _cmd="wget -t 2 -T 60 -O /tmp/beacon-config.yaml https://${GITHUB_RAW_URL}/extras/config.yaml >/dev/null 2>&1"
    if ! eval "$_cmd"; then
        err "Script failed to get, please check if the network can link ${GITHUB_RAW_URL}"
        return 0
    fi

    printf "Configure OAuth login? [Y/n]: "
    read -r beacon_enable_oauth_login
    case "$beacon_enable_oauth_login" in
        [Nn]*)
            beacon_oauth2_type=""
            beacon_github_oauth_client_id=""
            beacon_github_oauth_client_secret=""
            printf "OAuth login has been disabled. Password login will be configured."
            ;;
        *)
            echo "About the GitHub Oauth2 application: create it at https://github.com/settings/developers, no review required, and fill in the http(s)://domain_or_IP/oauth2/callback"
            echo "(Not recommended) About the Gitee Oauth2 application: create it at https://gitee.com/oauth/applications, no auditing required, and fill in the http(s)://domain_or_IP/oauth2/callback"
            printf "Please enter the OAuth2 provider (github/gitlab/jihulab/gitee, default github): "
            read -r beacon_oauth2_type
            printf "Please enter the Client ID of the Oauth2 application: "
            read -r beacon_github_oauth_client_id
            printf "Please enter the Client Secret of the Oauth2 application: "
            read -r beacon_github_oauth_client_secret
            ;;
    esac

    printf "Please enter the administrator username, separated by commas: "
    read -r beacon_admin_logins

    case "$beacon_enable_oauth_login" in
        [Nn]*)
            beacon_enable_password_login=Y
            printf "Please enter your panel password(default random): "
            read -r beacon_admin_panel_passwd
            ;;
        *)
            printf "Configure password login? [Y/n]: "
            read -r beacon_enable_password_login
            case "$beacon_enable_password_login" in
                [Nn]*)
                    beacon_admin_panel_passwd=""
                    ;;
                *)
                    printf "Please enter your panel password(default random): "
                    read -r beacon_admin_panel_passwd
                    ;;
            esac
            ;;
    esac
    case "$beacon_enable_oauth_login:$beacon_enable_password_login" in
        [Nn]*:[Nn]*)
            err "OAuth login and password login cannot both be left unconfigured"
            before_show_menu
            return 1
            ;;
    esac

    printf "Please enter the site title: "
    read -r beacon_site_title
    printf "Please enter the site access port: (default 8008)"
    read -r beacon_site_port
    printf "Please enter the RPC port to be used for Agent access: (default 5555)"
    read -r beacon_grpc_port

    if [ -z "$beacon_admin_logins" ] || [ -z "$beacon_site_title" ]; then
        err "Administrator username and site title cannot be empty"
        before_show_menu
        return 1
    fi
    case "$beacon_enable_oauth_login" in
        [Nn]*) ;;
        *)
            if [ -z "$beacon_github_oauth_client_id" ] || [ -z "$beacon_github_oauth_client_secret" ]; then
                err "OAuth2 application info cannot be empty when configuring OAuth login"
                before_show_menu
                return 1
            fi
            ;;
    esac

    if [ -z "$beacon_site_port" ]; then
        beacon_site_port=8008
    fi
    if [ -z "$beacon_grpc_port" ]; then
        beacon_grpc_port=5555
    fi
    case "$beacon_enable_oauth_login" in
        [Nn]*) ;;
        *)
            if [ -z "$beacon_oauth2_type" ]; then
                beacon_oauth2_type=github
            fi
            ;;
    esac
    case "$beacon_enable_password_login" in
        [Nn]*) ;;
        *)
            if [ -z "$beacon_admin_panel_passwd" ]; then
                beacon_admin_panel_passwd=$(cat /dev/urandom | tr -dc 'a-zA-Z0-9' | fold -w 16 | head -n 1)
            fi
            ;;
    esac
    sed -i "s/beacon_oauth2_type/${beacon_oauth2_type}/" /tmp/beacon-config.yaml
    sed -i "s/beacon_admin_logins/${beacon_admin_logins}/" /tmp/beacon-config.yaml
    beacon_admin_panel_passwd_escaped=$(printf '%s\n' "$beacon_admin_panel_passwd" | sed 's/[\\/&]/\\\\&/g')
    sed -i "s/beacon_admin_panel_passwd/${beacon_admin_panel_passwd_escaped}/" /tmp/beacon-config.yaml
    sed -i "s/beacon_grpc_port/${beacon_grpc_port}/" /tmp/beacon-config.yaml
    sed -i "s/beacon_github_oauth_client_id/${beacon_github_oauth_client_id}/" /tmp/beacon-config.yaml
    sed -i "s/beacon_github_oauth_client_secret/${beacon_github_oauth_client_secret}/" /tmp/beacon-config.yaml
    sed -i "s/beacon_language/zh-CN/" /tmp/beacon-config.yaml
    sed -i "s/beacon_site_title/${beacon_site_title}/" /tmp/beacon-config.yaml
    if [ "$IS_DOCKER_BEACON" = 1 ]; then
        sed -i "s/beacon_site_port/${beacon_site_port}/" /tmp/beacon-docker-compose.yaml
        if [ "$beacon_grpc_port" = "$beacon_site_port" ]; then
            # If the RPC port and site access port are the same, set the RPC port to 80 to share the HTTP port
            sed -i "s/beacon_grpc_port/5555/g" /tmp/beacon-docker-compose.yaml
            sed -i "s/${beacon_grpc_port}/80/g" /tmp/beacon-config.yaml
            echo "proxygrpcport: ${beacon_grpc_port:?beacon_grpc_port 0}" >> /tmp/beacon-config.yaml
        else
            sed -i "s/beacon_grpc_port/${beacon_grpc_port}/g" /tmp/beacon-docker-compose.yaml
        fi
        sed -i "s|beacon_image_url|${Docker_IMG}|" /tmp/beacon-docker-compose.yaml
    elif [ "$IS_DOCKER_BEACON" = 0 ]; then
        sed -i "s/80/${beacon_site_port}/" /tmp/beacon-config.yaml
    fi

    sudo mkdir -p $BEACON_DASHBOARD_PATH/data
    sudo mv -f /tmp/beacon-config.yaml ${BEACON_DASHBOARD_PATH}/data/config.yaml
    if [ "$IS_DOCKER_BEACON" = 1 ]; then
        sudo mv -f /tmp/beacon-docker-compose.yaml ${BEACON_DASHBOARD_PATH}/docker-compose.yaml
    fi

    if [ "$IS_DOCKER_BEACON" = 0 ]; then
        echo "Downloading service file"
        if [ "$os_alpine" != 1 ]; then
            _download="sudo wget -t 2 -T 60 -O $BEACON_DASHBOARD_SERVICE https://${GITHUB_RAW_URL}/services/beacon-dashboard.service >/dev/null 2>&1"
            if ! eval "$_download"; then
                err "File failed to get, please check if the network can link ${GITHUB_RAW_URL}"
                return 0
            fi
        else
            _download="sudo wget -t 2 -T 60 -O $BEACON_DASHBOARD_SERVICERC https://${GITHUB_RAW_URL}/services/beacon-dashboard >/dev/null 2>&1"
            if ! eval "$_download"; then
                err "File failed to get, please check if the network can link ${GITHUB_RAW_URL}"
                return 0
            fi
            sudo chmod +x $BEACON_DASHBOARD_SERVICERC
        fi
    fi

    success "=================================================="
    success "Dashboard configuration saved"
    success "Admin username(s): $beacon_admin_logins"
    if [ -n "$beacon_admin_panel_passwd" ]; then
        success "Admin password: $beacon_admin_panel_passwd"
    else
        success "Admin password: password login is not configured"
    fi
    success "Dashboard port: http://[IP]:$beacon_site_port"
    success "RPC port: $beacon_grpc_port"
    case "$beacon_enable_oauth_login" in
        [Nn]*) success "OAuth login: not configured" ;;
        *) success "OAuth login: configured" ;;
    esac
    success "=================================================="
    success "Dashboard configuration modified successfully, please wait for Dashboard self-restart to take effect"

    restart_and_update

    if [ $# = 0 ]; then
        before_show_menu
    fi
}

restart_and_update() {
    echo "> Restart and Update Dashboard"

    if [ "$IS_DOCKER_BEACON" = 1 ]; then
        _cmd="restart_and_update_docker"
    elif [ "$IS_DOCKER_BEACON" = 0 ]; then
        _cmd="restart_and_update_standalone"
    fi

    if eval "$_cmd"; then
        success "beacon Restart Successful"
        info "Default Dashboard address: domain:site_access_port"
    else
        err "The restart failed, probably because the boot time exceeded two seconds, please check the log information later"
    fi

    if [ $# = 0 ]; then
        before_show_menu
    fi
}

restart_and_update_docker() {
    update_docker_compose_image
    sudo $DOCKER_COMPOSE_COMMAND -f ${BEACON_DASHBOARD_PATH}/docker-compose.yaml pull
    sudo $DOCKER_COMPOSE_COMMAND -f ${BEACON_DASHBOARD_PATH}/docker-compose.yaml down
    sudo $DOCKER_COMPOSE_COMMAND -f ${BEACON_DASHBOARD_PATH}/docker-compose.yaml up -d
}

update_docker_compose_image() {
    yaml_file_path="${BEACON_DASHBOARD_PATH}/docker-compose.yaml"

    # Any :dev image tag: keep compose unchanged; pull fetches latest dev
    if grep -qE ':dev([[:space:]]|$|#)' "$yaml_file_path"; then
        return 0
    fi

    if grep -q "ghcr.io/railzen/beacon-dashboard" "$yaml_file_path"; then
        sed -i "s|ghcr.io/railzen/beacon-dashboard[^ ]*|ghcr.io/railzen/beacon-dashboard:latest|" "$yaml_file_path"
    elif grep -q "railzen/beacon-dashboard" "$yaml_file_path"; then
        sed -i "s|railzen/beacon-dashboard[^ ]*|${Docker_IMG}|" "$yaml_file_path"
    fi
}

restart_and_update_standalone() {
    _version=${BEACON_MAIN_VERSION}

    if [ -z "$_version" ]; then
        err "Fail to obtain Dashboard version, please check if the network can link https://api.github.com/repos/railzen/beacon/releases/latest"
        return 1
    else
        echo "The current latest version is: ${_version}"
    fi

    if [ "$os_alpine" != 1 ]; then
        sudo systemctl daemon-reload
        sudo systemctl stop beacon-dashboard
    else
        sudo rc-service beacon-dashboard stop
    fi

    if [ -z "$CN" ]; then
        BEACON_DASHBOARD_URL="https://${GITHUB_URL}/railzen/beacon/releases/download/${_version}/beacon-dashboard-linux-${os_arch}.zip"
    else
        BEACON_DASHBOARD_URL="https://${GITHUB_URL}/railzen/beacon/releases/download/${_version}/beacon-dashboard-linux-${os_arch}.zip"
    fi

    sudo wget -qO $BEACON_DASHBOARD_PATH/app.zip "$BEACON_DASHBOARD_URL" >/dev/null 2>&1 && sudo unzip -qq -o $BEACON_DASHBOARD_PATH/app.zip -d $BEACON_DASHBOARD_PATH && sudo mv $BEACON_DASHBOARD_PATH/beacon-dashboard-linux-$os_arch $BEACON_DASHBOARD_PATH/app && sudo rm $BEACON_DASHBOARD_PATH/app.zip
    sudo chmod +x $BEACON_DASHBOARD_PATH/app

    if [ "$os_alpine" != 1 ]; then
        sudo systemctl enable beacon-dashboard
        sudo systemctl restart beacon-dashboard
    else
        sudo rc-update add beacon-dashboard
        sudo rc-service beacon-dashboard restart
    fi
}

start_dashboard() {
    echo "> Start Dashboard"

    if [ "$IS_DOCKER_BEACON" = 1 ]; then
        _cmd="start_dashboard_docker"
    elif [ "$IS_DOCKER_BEACON" = 0 ]; then
        _cmd="start_dashboard_standalone"
    fi

    if eval "$_cmd"; then
        success "beacon Start Successful"
    else
        err "Failed to start, please check the log message later"
    fi

    if [ $# = 0 ]; then
        before_show_menu
    fi
}

start_dashboard_docker() {
    sudo $DOCKER_COMPOSE_COMMAND -f ${BEACON_DASHBOARD_PATH}/docker-compose.yaml up -d
}

start_dashboard_standalone() {
    if [ "$os_alpine" != 1 ]; then
        sudo systemctl start beacon-dashboard
    else
        sudo rc-service beacon-dashboard start
    fi
}

stop_dashboard() {
    echo "> Stop Dashboard"

    if [ "$IS_DOCKER_BEACON" = 1 ]; then
        _cmd="stop_dashboard_docker"
    elif [ "$IS_DOCKER_BEACON" = 0 ]; then
        _cmd="stop_dashboard_standalone"
    fi

    if eval "$_cmd"; then
        success "beacon Stop Successful"
    else
        err "Failed to stop, please check the log message later"
    fi

    if [ $# = 0 ]; then
        before_show_menu
    fi
}

stop_dashboard_docker() {
    sudo $DOCKER_COMPOSE_COMMAND -f ${BEACON_DASHBOARD_PATH}/docker-compose.yaml stop
}

stop_dashboard_standalone() {
    if [ "$os_alpine" != 1 ]; then
        sudo systemctl stop beacon-dashboard
    else
        sudo rc-service beacon-dashboard stop
    fi
}

restart_dashboard() {
    echo "> Restart Dashboard"

    if [ "$IS_DOCKER_BEACON" = 1 ]; then
        stop_dashboard_docker
        if start_dashboard_docker; then
            success "beacon Restart Successful"
        else
            err "Failed to restart, please check the log message later"
        fi
    elif [ "$IS_DOCKER_BEACON" = 0 ]; then
        stop_dashboard_standalone
        if start_dashboard_standalone; then
            success "beacon Restart Successful"
        else
            err "Failed to restart, please check the log message later"
        fi
    fi

    if [ $# = 0 ]; then
        before_show_menu
    fi
}

show_dashboard_log() {
    echo "> View Dashboard Log"

    if [ "$IS_DOCKER_BEACON" = 1 ]; then
        show_dashboard_log_docker
    elif [ "$IS_DOCKER_BEACON" = 0 ]; then
        show_dashboard_log_standalone
    fi

    if [ $# = 0 ]; then
        before_show_menu
    fi
}

show_dashboard_log_docker() {
    sudo $DOCKER_COMPOSE_COMMAND -f ${BEACON_DASHBOARD_PATH}/docker-compose.yaml logs -f
}

show_dashboard_log_standalone() {
    if [ "$os_alpine" != 1 ]; then
        sudo journalctl -xf -u beacon-dashboard.service
    else
        sudo tail -n 10 /var/log/beacon-dashboard.err
    fi
}

uninstall_dashboard() {
    echo "> Uninstall Dashboard"

    if [ "$IS_DOCKER_BEACON" = 1 ]; then
        uninstall_dashboard_docker
    elif [ "$IS_DOCKER_BEACON" = 0 ]; then
        uninstall_dashboard_standalone
    fi

    clean_all

    if [ $# = 0 ]; then
        echo "Uninstall Success！"
        exit 0
    fi
}

uninstall_dashboard_docker() {
    sudo $DOCKER_COMPOSE_COMMAND -f ${BEACON_DASHBOARD_PATH}/docker-compose.yaml down
    sudo rm -rf $BEACON_DASHBOARD_PATH
    sudo docker rmi -f railzen/beacon-dashboard >/dev/null 2>&1
    sudo docker rmi -f registry.cn-shanghai.aliyuncs.com/railzen/beacon-dashboard >/dev/null 2>&1
}

uninstall_dashboard_standalone() {
    sudo rm -rf $BEACON_DASHBOARD_PATH

    if [ "$os_alpine" != 1 ]; then
        sudo systemctl disable beacon-dashboard
        sudo systemctl stop beacon-dashboard
    else
        sudo rc-update del beacon-dashboard
        sudo rc-service beacon-dashboard stop
    fi

    if [ "$os_alpine" != 1 ]; then
        sudo rm $BEACON_DASHBOARD_SERVICE
    else
        sudo rm $BEACON_DASHBOARD_SERVICERC
    fi
}

show_agent_log() {
    echo "> View Agent Log"

    if [ "$os_alpine" != 1 ]; then
        sudo journalctl -xf -u beacon-agent.service
    else
        sudo tail -n 10 /var/log/beacon-agent.err
    fi

    if [ $# = 0 ]; then
        before_show_menu
    fi
}

uninstall_agent() {
    echo "> Uninstall Agent"

    sudo ${BEACON_AGENT_PATH}/beacon-agent service uninstall

    sudo rm -rf $BEACON_AGENT_PATH
    clean_all

    if [ $# = 0 ]; then
        before_show_menu
    fi
}

update_agent(){
    install_base
    selinux
    _version=${BEACON_AGENT_DEFAULT_VERSION}

    # beacon Folder
    sudo mkdir -p $BEACON_AGENT_PATH

    if [ -z "$CN" ]; then
        BEACON_AGENT_URL="https://${GITHUB_URL}/railzen/beacon/releases/download/${_version}/beacon-agent_linux_${os_arch}.zip"
    else
        BEACON_AGENT_URL="https://${GITHUB_URL}/railzen/beacon/releases/download/${_version}/beacon-agent_linux_${os_arch}.zip"
    fi

    _cmd="wget -t 2 -T 60 -O beacon-agent_linux_${os_arch}.zip $BEACON_AGENT_URL >/dev/null 2>&1"
    if ! eval "$_cmd"; then
        return 1
    fi

    sudo unzip -qo beacon-agent_linux_${os_arch}.zip &&
        sudo mv -f beacon-agent $BEACON_AGENT_PATH &&
        sudo rm -rf beacon-agent_linux_${os_arch}.zip

    [ -f "${BEACON_AGENT_PATH}/beacon-agent" ] && sudo ${BEACON_AGENT_PATH}/beacon-agent service restart
}

restart_agent() {
    echo "> Restart Agent"

    sudo ${BEACON_AGENT_PATH}/beacon-agent service restart

    if [ $# = 0 ]; then
        before_show_menu
    fi
}

clean_all() {
    if [ -z "$(ls -A ${BEACON_BASE_PATH})" ]; then
        sudo rm -rf ${BEACON_BASE_PATH}
    fi
}

show_usage() {
    echo "beacon Management Script Usage: "
    echo "--------------------------------------------------------"
    echo "./beacon.sh                            - Show Menu"
    echo "./beacon.sh install_dashboard          - Install Dashboard"
    echo "./beacon.sh modify_dashboard_config    - Modify Dashboard Configuration"
    echo "./beacon.sh start_dashboard            - Start Dashboard"
    echo "./beacon.sh stop_dashboard             - Stop Dashboard"
    echo "./beacon.sh restart_dashboard          - Restart Dashboard"
    echo "./beacon.sh restart_and_update         - Update Dashboard"
    echo "./beacon.sh show_dashboard_log         - View Dashboard Log"
    echo "./beacon.sh uninstall_dashboard        - Uninstall Dashboard"
    echo "--------------------------------------------------------"
    echo "./beacon.sh install_agent              - Install Agent"
    echo "./beacon.sh modify_agent_config        - Modify Agent Configuration"
    echo "./beacon.sh show_agent_log             - View Agent Log"
    echo "./beacon.sh uninstall_agent            - Uninstall Agent"
    echo "./beacon.sh restart_agent              - Restart Agent"
    echo "./beacon.sh update_script              - Update Script"
    echo "--------------------------------------------------------"
}

show_menu() {
    clear
    printf "
    ${green}beacon Management Script For ${BEACON_MAIN_VERSION}${plain}
    --- https://github.com/railzen/beacon ---
    ${green}1.${plain}  Install Dashboard
    ${green}2.${plain}  Modify Dashbaord Configuration
    ${green}3.${plain}  Restart Dashboard
    ${green}4.${plain}  Stop Dashboard
    ${green}5.${plain}  Update Dashboard
    ${green}6.${plain}  View Dashboard Log
    ${green}7.${plain}  Uninstall Dashboard
    ————————————————-
    ${green}8.${plain}  Install Agent
    ${green}9.${plain}  Modify Agent Configuration
    ${green}10.${plain} View Agent Log
    ${green}11.${plain} Uninstall Agent
    ${green}12.${plain} Restart Agent
    ————————————————-
    ${green}99.${plain} Update Script
    ————————————————-
    ${green}0.${plain}  Exit Script
    "
    echo && printf "Please enter [0-13]: " && read -r num
    case "${num}" in
        0)
            exit 0
            ;;
        1)
            install_dashboard
            ;;
        2)
            modify_dashboard_config
            ;;
        3)
            restart_dashboard
            ;;
        4)
            stop_dashboard
            ;;
        5)
            restart_and_update
            ;;
        6)
            show_dashboard_log
            ;;
        7)
            uninstall_dashboard
            ;;
        8)
            install_agent
            ;;
        9)
            modify_agent_config
            ;;
        10)
            show_agent_log
            ;;
        11)
            uninstall_agent
            ;;
        12)
            restart_agent
            ;;
        99)
            update_script
            ;;
        *)
            err "Please enter the correct number [0-13]"
            before_show_menu
            ;;
    esac
}

pre_check
installation_check

if [ $# -gt 0 ]; then
    case $1 in
        "install_dashboard")
            select_version
            install_dashboard 0
            ;;
        "modify_dashboard_config")
            modify_dashboard_config 0
            ;;
        "start_dashboard")
            start_dashboard 0
            ;;
        "stop_dashboard")
            stop_dashboard 0
            ;;
        "restart_dashboard")
            restart_dashboard 0
            ;;
        "restart_and_update")
            restart_and_update 0
            ;;
        "show_dashboard_log")
            show_dashboard_log 0
            ;;
        "uninstall_dashboard")
            uninstall_dashboard 0
            ;;
        "install_agent")
            shift
            if [ $# -ge 3 ]; then
                install_agent "$@"
            else
                install_agent 0
            fi
            ;;
        "discover_agent")
            shift
            if [ $# -ge 3 ]; then
                discover_agent "$@"
            else
                echo "Input arameters error"
                exit -1
            fi
            ;;
        "modify_agent_config")
            modify_agent_config 0
            ;;
        "show_agent_log")
            show_agent_log 0
            ;;
        "uninstall_agent")
            uninstall_agent 0
            ;;
        "restart_agent")
            restart_agent 0
            ;;
        "update_script")
            update_script 0
            ;;
        "update_agent")
            update_agent 0
            ;;
        *) show_usage ;;
    esac
else
    #select_version
    show_menu
fi
