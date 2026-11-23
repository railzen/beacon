#!/bin/bash

#========================================================
#   System Required: macOS 10.13+
#   Description: beacon agent Install Script (macOS)
#   Github: https://github.com/railzen/beacon
#========================================================

BEACON_BASE_PATH="/opt/beacon"
BEACON_AGENT_PATH="${BEACON_BASE_PATH}/agent"

red='\033[0;31m'
green='\033[0;32m'
yellow='\033[0;33m'
plain='\033[0m'
export PATH=$PATH:/usr/local/bin

pre_check() {
    # check root
    [[ $EUID -ne 0 ]] && echo -e "${red}ERROR: ${plain} This script must be run with the root user!\n" && exit 1

    ## os_arch
    if [[ $(uname -m | grep 'x86_64') != "" ]]; then
        os_arch="amd64"
    elif [[ $(uname -m | grep 'arm64\|arm64e') != "" ]]; then
        os_arch="arm64"
    fi

    GITHUB_URL="${CUSTOM_MIRROR:-github.com}"
}

before_show_menu() {
    echo && echo -n -e "${yellow}* Press Enter to return to the main menu *${plain}" && read temp
    show_menu
}

install_agent() {
    echo -e "> Install beacon agent"

    echo -e "Obtaining Agent version"

    local version=$(curl -m 10 -sL "https://api.github.com/repos/railzen/beacon/releases/latest" | grep "tag_name" | head -n 1 | awk -F ":" '{print $2}' | sed 's/\"//g;s/,//g;s/ //g')

    if [ ! -n "$version" ]; then
        echo -e "Fail to obtaine agent version, please check if the network can link https://api.github.com/repos/railzen/beacon/releases/latest"
        return 0
    else
        echo -e "The current latest version is: ${version}"
    fi

    # beacon agent Folder
    mkdir -p $BEACON_AGENT_PATH
    chmod -R 755 $BEACON_AGENT_PATH

    echo -e "Downloading Agent"
    BEACON_AGENT_URL="https://${GITHUB_URL}/railzen/beacon/releases/download/${version}/beacon-agent_darwin_${os_arch}.zip"
    curl -o beacon-agent_darwin_${os_arch}.zip -L -f --retry 2 --retry-max-time 60 $BEACON_AGENT_URL >/dev/null 2>&1
    if [[ $? != 0 ]]; then
        echo -e "${red}Fail to download agent, please check if the network can link ${GITHUB_URL}${plain}"
        return 0
    fi

    unzip -qo beacon-agent_darwin_${os_arch}.zip &&
        mv beacon-agent $BEACON_AGENT_PATH &&
        rm -rf beacon-agent_darwin_${os_arch}.zip README.md

    if [ $# -ge 3 ]; then
        modify_agent_config "$@"
    else
        modify_agent_config 0
    fi

    if [[ $# == 0 ]]; then
        before_show_menu
    fi
}

modify_agent_config() {
    echo -e "> Modify Agent Configuration"

    if [ $# -lt 3 ]; then
        echo "Please add Agent in the admin panel first, record the secret" &&
            read -ep "Please enter a domain that resolves to the IP where the panel is located (no CDN sets): " beacon_grpc_host &&
            read -ep "Please enter the panel RPC port (default 5555): " beacon_grpc_port &&
            read -ep "Please enter the Agent secret: " beacon_client_secret &&
            read -ep "Do you want to enable SSL/TLS encryption for the gRPC port (--tls)? Press [y] if yes, the default is not required, and users can press Enter to skip if you don't understand: " beacon_grpc_proxy
        grep -qiw 'Y' <<<"${beacon_grpc_proxy}" && args='--tls'
        if [[ -z "${beacon_grpc_host}" || -z "${beacon_client_secret}" ]]; then
            echo -e "${red}All options cannot be empty${plain}"
            before_show_menu
            return 1
        fi
        if [[ -z "${beacon_grpc_port}" ]]; then
            beacon_grpc_port=5555
        fi
    else
        beacon_grpc_host=$1
        beacon_grpc_port=$2
        beacon_client_secret=$3
        shift 3
        if [ $# -gt 0 ]; then
            args=" $*"
        fi
    fi

    ${BEACON_AGENT_PATH}/beacon-agent service install -s "$beacon_grpc_host:$beacon_grpc_port" -p $beacon_client_secret $args >/dev/null 2>&1

    if [ $? -ne 0 ]; then
        ${BEACON_AGENT_PATH}/beacon-agent service uninstall >/dev/null 2>&1
        ${BEACON_AGENT_PATH}/beacon-agent service install -s "$beacon_grpc_host:$beacon_grpc_port" -p $beacon_client_secret $args >/dev/null 2>&1
    fi

    echo -e "Agent configuration ${green} modified successfully, please wait for agent self-restart to take effect${plain}"

    #if [[ $# == 0 ]]; then
    #    before_show_menu
    #fi
}

show_agent_log() {
    echo -e "> > View Agent Log"

    tail -n 10 /var/log/beacon-agent.err.log

    if [[ $# == 0 ]]; then
        before_show_menu
    fi
}

uninstall_agent() {
    echo -e "> Uninstall Agent"

    ${BEACON_AGENT_PATH}/beacon-agent service uninstall

    rm -rf $BEACON_AGENT_PATH
    clean_all

    if [[ $# == 0 ]]; then
        before_show_menu
    fi
}

restart_agent() {
    echo -e "> Restart Agent"

    ${BEACON_AGENT_PATH}/beacon-agent service restart

    if [[ $# == 0 ]]; then
        before_show_menu
    fi
}

clean_all() {
    if [ -z "$(ls -A ${BEACON_BASE_PATH})" ]; then
        rm -rf ${BEACON_BASE_PATH}
    fi
}

show_usage() {
    echo "beacon agent Management Script Usage: "
    echo "--------------------------------------------------------"
    echo "./beacon.command install_agent              - Install Agent"
    echo "./beacon.command modify_agent_config        - Modify Agent Configuration"
    echo "./beacon.command show_agent_log             - View Agent Log"
    echo "./beacon.command uninstall_agent            - Uninstall Agent"
    echo "./beacon.command restart_agent              - Restart Agent"
    echo "--------------------------------------------------------"
}

show_menu() {
    echo -e "
    ${green}beacon agent Management Script${plain} ${red}macOS${plain}
    --- https://github.com/railzen/beacon ---
    ${green}1.${plain}  Install Agent
    ${green}2.${plain}  Modify Agent Configuration
    ${green}3.${plain}  View Agent Log
    ${green}4.${plain}  Uninstall Agent
    ${green}5.${plain}  Restart Agent
    ————————————————-
    ${green}0.${plain}  Exit Script
    "
    echo && read -ep "Please enter [0-5]: " num
    case "${num}" in
        0)
            exit 0
            ;;
        1)
            install_agent
            ;;
        2)
            modify_agent_config
            ;;
        3)
            show_agent_log
            ;;
        4)
            uninstall_agent
            ;;
        5)
            restart_agent
            ;;
        *)
            echo -e "${red}Please enter the correct number [0-5]${plain}"
            ;;
    esac
}

pre_check

if [[ $# > 0 ]]; then
    case $1 in
        "install_agent")
            shift
            if [ $# -ge 3 ]; then
                install_agent "$@"
            else
                install_agent 0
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
        *) show_usage ;;
    esac
else
    show_menu
fi
